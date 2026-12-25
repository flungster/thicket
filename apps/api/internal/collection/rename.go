// Option renames reaching the saved views (specs/collections.md §2.3): when
// an option is renamed, every saved view that uses the old value — filter
// conditions and board columnOrder — changes in the same transaction as the
// schema.

package collection

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
)

// applyOptionRenameToViews rewrites the value in every live view's
// definition and stores the changed views.
func applyOptionRenameToViews(ctx context.Context, q *db.Queries, actor auth.User, pageID uuid.UUID, rename OptionRename) error {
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
		if !rewriteRename(def, rename) {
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

// rewriteRename applies one rename to a decoded view definition and reports
// whether anything changed.
func rewriteRename(def map[string]any, rename OptionRename) bool {
	changed := false
	if filter, ok := def["filter"]; ok {
		if c := rewriteFilterValue(filter, rename); c {
			changed = true
		}
	}
	if board, ok := def["board"].(map[string]any); ok {
		if order, ok := board["columnOrder"].([]any); ok {
			replaced := false
			for i, item := range order {
				if s, ok := item.(string); ok && s == rename.From {
					order[i] = rename.To
					replaced = true
				}
			}
			if replaced {
				changed = true
			}
		}
	}
	return changed
}

// rewriteFilterValue walks a filter tree (COL§3) replacing the old value in
// conditions on the renamed property.
func rewriteFilterValue(node any, rename OptionRename) bool {
	switch n := node.(type) {
	case map[string]any:
		if children, ok := n["and"].([]any); ok {
			return rewriteAny(children, rename)
		}
		if children, ok := n["or"].([]any); ok {
			return rewriteAny(children, rename)
		}
		// A condition: { property, op, value? }.
		key, _ := n["property"].(string)
		if key != rename.Key {
			return false
		}
		value, ok := n["value"]
		if !ok {
			return false
		}
		switch v := value.(type) {
		case string:
			if v == rename.From {
				n["value"] = rename.To
				return true
			}
		case []any:
			replaced := false
			for i, item := range v {
				if s, ok := item.(string); ok && s == rename.From {
					v[i] = rename.To
					replaced = true
				}
			}
			return replaced
		}
		return false
	default:
		return false
	}
}

func rewriteAny(nodes []any, rename OptionRename) bool {
	changed := false
	for _, node := range nodes {
		if rewriteFilterValue(node, rename) {
			changed = true
		}
	}
	return changed
}
