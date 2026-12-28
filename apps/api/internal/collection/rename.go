// Schema changes reaching the saved views (specs/collections.md §2.3):
// when an option is renamed, every saved view that uses the old value — filter
// conditions and board columnOrder — changes in the same transaction as the
// schema; when a property is removed or retyped, its dead filter conditions,
// sort keys and groupBy are pruned the same way.

package collection

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// applyOptionRenamesToViews rewrites every rename in each live view's
// definition. All replacements read the original value, so a swap (Todo → Doing
// and Doing → Todo in one save) keeps both sides instead of collapsing them.
func applyOptionRenamesToViews(ctx context.Context, q *db.Queries, actor auth.User, pageID uuid.UUID, renames []OptionRename) error {
	return rewriteViews(ctx, q, actor, pageID, func(def *ViewDefinition, _ ref.ViewType) bool {
		return renameInDefinition(def, renames)
	})
}

// pruneViewsForSchema repairs every saved view after a schema change. It runs in
// the PutSchema transaction, right beside the option-rename rewrite.
func pruneViewsForSchema(ctx context.Context, q *db.Queries, actor auth.User, pageID uuid.UUID, before, after Schema) error {
	return rewriteViews(ctx, q, actor, pageID, func(def *ViewDefinition, viewType ref.ViewType) bool {
		return pruneDefinition(def, viewType, before, after)
	})
}

// rewriteViews passes every live view's definition to change and stores those
// it reports as changed. A definition that does not decode is left alone.
func rewriteViews(ctx context.Context, q *db.Queries, actor auth.User, pageID uuid.UUID, change func(*ViewDefinition, ref.ViewType) bool) error {
	views, err := q.ListLiveCollectionViews(ctx, pgutil.UUID(pageID))
	if err != nil {
		return fmt.Errorf("list views to rewrite: %w", err)
	}
	for _, view := range views {
		def, err := decodeViewDefinition(view.Definition)
		if err != nil || !change(&def, view.ViewTypeKey) {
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

// pruneDefinition drops what a schema change made invalid and reports whether
// there was anything: filter conditions that no longer compile (removed
// property, operator or value, COL§4 rule 1), sort keys of removed properties
// and a groupBy that can no longer group. BOARD views keep their groupBy: a
// board needs it (COL§3), and the view type never changes, so dropping it would
// leave nothing queryable.
func pruneDefinition(def *ViewDefinition, viewType ref.ViewType, before, after Schema) bool {
	old, next := indexProps(before), indexProps(after)
	removed := func(key string) bool { // never "title", which no schema lists (COL§2)
		_, was := old[key]
		_, is := next[key]
		return was && !is
	}
	changed := false

	if def.Filter != nil {
		b := newBuilder(after, nil)
		pruned, filterChanged := def.Filter.prune(func(n *FilterNode) bool {
			_, err := b.condition(n)
			return err == nil
		})
		def.Filter = pruned
		changed = filterChanged
	}

	kept := slices.DeleteFunc(slices.Clone(def.Sort), func(s ViewSort) bool { return removed(s.Property) })
	if len(kept) != len(def.Sort) {
		def.Sort = kept
		if len(kept) == 0 {
			def.Sort = nil // position and id still order the rows
		}
		changed = true
	}

	if def.GroupBy != nil && viewType != ref.ViewTypeBoard {
		p, known := next[*def.GroupBy]
		if removed(*def.GroupBy) || known && p.Type != old[p.Key].Type && !groupable(p.Type) {
			def.GroupBy = nil
			changed = true
		}
	}
	return changed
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

// renameInDefinition applies every rename to a definition in one pass, each
// value looked up once, and reports whether anything changed.
func renameInDefinition(def *ViewDefinition, renames []OptionRename) bool {
	changed := def.Filter != nil && def.Filter.rename(renames)
	if def.Board == nil || def.GroupBy == nil {
		return changed
	}
	// The board's columns are the options of the grouped property.
	for i, option := range def.Board.ColumnOrder {
		if to, ok := renameTarget(*def.GroupBy, option, renames); ok {
			def.Board.ColumnOrder[i] = to
			changed = true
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
