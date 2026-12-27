// Schema changes reaching the saved views (specs/collections.md §2.3, R6-F31):
// when an option is renamed, every saved view that uses the old value — filter
// conditions and board columnOrder — changes in the same transaction as the
// schema; when a property is removed or retyped, its dead filter conditions,
// sort keys and groupBy are pruned the same way.

package collection

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// applyOptionRenamesToViews rewrites every rename in each live view's
// definition and stores the changed views. All replacements read the original
// value, so a swap (Todo → Doing and Doing → Todo in one save) keeps both
// sides instead of collapsing them.
func applyOptionRenamesToViews(ctx context.Context, q *db.Queries, actor auth.User, pageID uuid.UUID, renames []OptionRename) error {
	views, err := q.ListLiveCollectionViews(ctx, pgutil.UUID(pageID))
	if err != nil {
		return fmt.Errorf("list views for rename: %w", err)
	}
	for _, view := range views {
		var def map[string]any
		if len(view.Definition) > 0 {
			if err := json.Unmarshal(view.Definition, &def); err != nil {
				// A definition this code cannot parse is left alone.
				continue
			}
		}
		if !rewriteRenames(def, renames) {
			continue
		}
		encoded, err := json.Marshal(def)
		if err != nil {
			return fmt.Errorf("encode view definition: %w", err)
		}
		if _, err := q.UpdateCollectionViewDefinition(ctx, db.UpdateCollectionViewDefinitionParams{
			ID:         view.ID,
			Definition: encoded,
			UpdatedBy:  pgutil.UUID(actor.ID),
		}); err != nil {
			return fmt.Errorf("update view %s: %w", pgutil.FromUUID(view.ID), err)
		}
	}
	return nil
}

// pruneViewsForSchema repairs every saved view after the schema changes
// (R6-F31): for each property that was removed or retyped it drops filter
// conditions the new schema does not allow (dead properties, operators and
// values alike), collapses groups that empty out,
// removes sort keys of deleted properties and clears a groupBy that can no
// longer be grouped. It runs in the PutSchema transaction, right beside the
// option-rename rewrite; views with no change are left untouched.
func pruneViewsForSchema(ctx context.Context, q *db.Queries, actor auth.User, pageID uuid.UUID, oldSchema Schema, next Schema) error {
	nextProps := indexProps(next)

	removed := map[string]bool{}             // keys dropped from the schema.
	retyped := map[string]ref.PropertyType{} // old key -> new type.
	for _, p := range oldSchema.Properties {
		if np, ok := nextProps[p.Key]; !ok {
			removed[p.Key] = true
		} else if np.Type != p.Type {
			retyped[p.Key] = np.Type // the values convert; only invalid parts go.
		}
	}

	views, err := q.ListLiveCollectionViews(ctx, pgutil.UUID(pageID))
	if err != nil {
		return fmt.Errorf("list views for schema change: %w", err)
	}
	for _, view := range views {
		var def map[string]any
		if len(view.Definition) > 0 {
			if err := json.Unmarshal(view.Definition, &def); err != nil {
				// A definition this code cannot parse is left alone.
				continue
			}
		}
		if !pruneDefinition(def, view.ViewTypeKey, next, removed, retyped) { // changed?
			continue
		}
		encoded, err := json.Marshal(def)
		if err != nil {
			return fmt.Errorf("encode view definition: %w", err)
		}
		if _, err := q.UpdateCollectionViewDefinition(ctx, db.UpdateCollectionViewDefinitionParams{
			ID:         view.ID,
			Definition: encoded,
			UpdatedBy:  pgutil.UUID(actor.ID),
		}); err != nil {
			return fmt.Errorf("update view %s: %w", pgutil.FromUUID(view.ID), err)
		}
	}
	return nil
}

// pruneDefinition applies one schema change to a decoded view definition and
// reports whether anything was pruned. "title" never leaves: it is reserved,
// not a schema property (COL§2). BOARD views keep their grouping reference:
// a board needs both its board config and groupBy (COL§3), the type never
// changes, so dropping one would leave nothing queryable — the rows still load.
func pruneDefinition(def map[string]any, viewType ref.ViewType, schema Schema, removed map[string]bool, retyped map[string]ref.PropertyType) bool {
	changed := false

	if filter, present := def["filter"]; present { // dead conditions and empty groups go.
		b := newBuilder(schema, nil) // compile each survivor against the new schema... (COL§4 rule 1).
		pruned, alive, changedFilter := pruneFilterNode(filter, removed, b)
		if !alive { // the whole filter was pruned away.
			delete(def, "filter")
			changed = true
		} else if changedFilter { // something inside was dropped or unwrapped.
			def["filter"] = pruned
			changed = true
		}
	}

	if sortList, present := def["sort"].([]any); present && len(sortList) > 0 { // sort keys of removed properties go.
		kept := make([]any, 0, len(sortList))
		for _, entry := range sortList {
			if n, ok := entry.(map[string]any); !ok || removed[asString(n["property"])] {
				continue // the key is gone (or malformed in a removed field).
			}
			kept = append(kept, entry)
		}
		switch { // keep the empty case out of stored definitions.
		case len(kept) == 0: // nothing left to sort by; position and id still order.
			delete(def, "sort")
			changed = true
		case len(kept) != len(sortList): // some keys went.
			def["sort"] = kept
			changed = true
		}
	}

	if groupBy, present := def["groupBy"].(string); present && viewType != ref.ViewTypeBoard { // a retyped column may lose the right to group.
		if removed[groupBy] || (func() bool { // new type cannot be grouped?
			t, ok := retyped[groupBy]
			return ok && !groupable(t)
		}()) {
			delete(def, "groupBy") // boards need groupBy (COL§3): drop the board too.
			delete(def, "board")   // a board without grouping is invalid (COL§3).
			changed = true
		}
	}

	return changed
}

// pruneFilterNode returns the pruned filter node, whether it survives and
// whether anything inside was dropped or unwrapped. A condition dies when its
// property was removed, or when it no longer compiles against the new schema —
// operator and value alike (COL§4 rule 1). An and/or group with nothing left
// is dropped; one survivor unwraps to the bare condition.
func pruneFilterNode(node any, removed map[string]bool, b *builder) (any, bool, bool) {
	n, ok := node.(map[string]any)
	if !ok { // not a condition or group: drop it.
		return nil, false, true
	}
	for _, kind := range []string{"and", "or"} { // group nodes recurse first.
		children, isGroup := n[kind].([]any)
		if !isGroup { // this node has no such key; try the other kind or fall through.
			continue
		}
		touched := false // a child was dropped or modified inside.
		kept := make([]any, 0, len(children))
		for _, child := range children {
			pruned, alive, changedChild := pruneFilterNode(child, removed, b)
			if !alive { // one condition went.
				touched = true
				continue
			}
			if changedChild { // a nested group collapsed or unwrapped.
				touched = true
			}
			kept = append(kept, pruned)
		}
		switch len(kept) { // empty groups collapse; one survivor unwraps.
		case 0: // the group has no conditions left.
			return nil, false, true
		case 1: // a single condition needs no group wrapper.
			return kept[0], true, touched || len(children) != 1 // unwrapping is a change too.
		default: // keep the survivors in order.
			if touched { // some child went or changed shape.
				n[kind] = kept
			}
			return n, true, touched
		}
	}

	key := asString(n["property"]) // a bare condition: check it against the schema.
	if removed[key] {              // the column is gone; "title" never enters these maps.
		return nil, false, true // the condition is dead.
	}
	if _, err := b.condition(n); err != nil { // the new schema must accept it... (COL§4 rule 1)
		return nil, false, true // operator and value alike.
	}
	return n, true, false // the condition survives unchanged.
}

// groupable reports whether a column of this type may be grouped (COL§3.1).
func groupable(t ref.PropertyType) bool {
	switch t { // the same four types BuildGroupTotalsQuery accepts.
	case ref.PropertyTypeSelect, ref.PropertyTypeStatus, ref.PropertyTypePerson, ref.PropertyTypeCheckbox:
		return true
	default: // TEXT and friends cannot form groups.
		return false
	}
}

// asString renders a JSON value that should be a string; anything else is "".
func asString(v any) string { // keeps the pruning safe on malformed input.
	if s, ok := v.(string); ok { // missing keys and wrong types become "".
		return s
	}
	return "" // never crash on garbage stored in a legacy view.
}

// rewriteRenames applies every rename to a decoded view definition in one
// pass and reports whether anything changed. Each replacement looks up the
// original value against all renames, so values traded in one save do not get
// rewritten twice.
func rewriteRenames(def map[string]any, renames []OptionRename) bool {
	changed := false
	if filter, ok := def["filter"]; ok && rewriteFilterValues(filter, renames) {
		changed = true
	}
	if board, ok := def["board"].(map[string]any); ok { // the columns are options of the grouped property... (COL§3)
		if order, ok := board["columnOrder"].([]any); ok { // ... rewritten by their value.
			for i, item := range order {
				s, isString := item.(string)
				if !isString {
					continue
				}
				for _, r := range renames { // every rename applies from the original value... (COL§2.3)
					if s == r.From { // ... and the first match wins for duplicate sources.
						order[i] = r.To
						changed = true
						break
					}
				}
			}
		}
	}
	return changed
}

// renameTarget finds the replacement for value among renames on key, or reports none.
func renameTarget(key, value string, renames []OptionRename) (string, bool) {
	for _, r := range renames {
		if r.Key == key && r.From == value {
			return r.To, true // the first match wins for duplicate sources.
		}
	}
	return "", false
}

// rewriteFilterValues walks a filter tree (COL§3) replacing renamed values in
// conditions on the affected properties.
func rewriteFilterValues(node any, renames []OptionRename) bool {
	switch n := node.(type) {
	case map[string]any:
		if children, ok := n["and"].([]any); ok {
			return rewriteFilterAny(children, renames)
		}
		if children, ok := n["or"].([]any); ok {
			return rewriteFilterAny(children, renames)
		}
		// A condition: { property, op, value? }.
		key, _ := n["property"].(string)
		value, ok := n["value"]
		if !ok {
			return false
		}
		switch v := value.(type) {
		case string:
			if to, hit := renameTarget(key, v, renames); hit {
				n["value"] = to // replaced from the original value... (COL§2.3)
				return true
			}
			return false
		case []any: // multi-values replace each matching entry.
			replaced := false
			for i, item := range v {
				s, isString := item.(string)
				if !isString {
					continue
				}
				if to, hit := renameTarget(key, s, renames); hit { // ... never chained through another rename.
					v[i] = to
					replaced = true
				}
			}
			return replaced
		default: // no value or a type this code does not rewrite.
			return false
		}
	default: // groups and conditions only.
		return false
	}
}

func rewriteFilterAny(nodes []any, renames []OptionRename) bool {
	changed := false
	for _, node := range nodes {
		if rewriteFilterValues(node, renames) {
			changed = true
		}
	}
	return changed
}
