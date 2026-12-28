package collection

import (
	"encoding/json"
	"fmt"

	"github.com/flungster/thicket/apps/api/internal/ref"
)

// FilterNode is one node of a view's filter tree (COL§3): a group when And or
// Or is set, and a condition otherwise.
type FilterNode struct {
	And []FilterNode `json:"and,omitzero"`
	Or  []FilterNode `json:"or,omitzero"`

	Property string             `json:"property,omitzero"`
	Op       ref.FilterOperator `json:"op,omitzero"`
	Value    FilterValue        `json:"value,omitzero"`
}

// FilterValue is a condition's value: any JSON value, null included. Set tells
// null from a missing value, which only some operators allow.
type FilterValue struct {
	Set bool
	V   any
}

// IsZero makes omitzero leave out a missing value and keep null.
func (v FilterValue) IsZero() bool { return !v.Set }

// MarshalJSON writes the value itself.
func (v FilterValue) MarshalJSON() ([]byte, error) { return json.Marshal(v.V) }

// UnmarshalJSON reads any value; encoding/json calls it for null too.
func (v *FilterValue) UnmarshalJSON(raw []byte) error {
	v.Set = true
	return json.Unmarshal(raw, &v.V)
}

// UnmarshalJSON decodes a node on its own, so the view decoder's strictness
// does not reach into the tree: an unknown key there is ignored.
func (n *FilterNode) UnmarshalJSON(raw []byte) error {
	type plain FilterNode
	return json.Unmarshal(raw, (*plain)(n))
}

// group returns the key and the children of a group node; ok is false for a
// condition.
func (n *FilterNode) group() (kind string, children []FilterNode, ok bool) {
	switch {
	case n.And != nil:
		return "and", n.And, true
	case n.Or != nil:
		return "or", n.Or, true
	default:
		return "", nil, false
	}
}

// size counts the conditions of the tree and measures its depth: a condition is
// depth 1, and each group adds one. It refuses empty groups and empty nodes.
func (n *FilterNode) size() (conds, depth int, err error) {
	kind, children, ok := n.group()
	if !ok {
		if n.Property == "" {
			return 0, 0, fmt.Errorf("filter node is neither and, or nor a condition")
		}
		return 1, 1, nil
	}
	if len(children) == 0 {
		return 0, 0, fmt.Errorf("filter %s must be a non-empty array", kind)
	}
	for i := range children {
		c, d, err := children[i].size()
		if err != nil {
			return 0, 0, err
		}
		conds += c
		depth = max(depth, d)
	}
	return conds, depth + 1, nil
}

// prune drops every condition for which keep is false. A group with nothing
// left goes too, and one with a single survivor becomes that node. It returns
// nil when the whole tree goes; changed is false when nothing was dropped.
func (n *FilterNode) prune(keep func(*FilterNode) bool) (pruned *FilterNode, changed bool) {
	kind, children, ok := n.group()
	if !ok {
		if keep(n) {
			return n, false
		}
		return nil, true
	}
	kept := make([]FilterNode, 0, len(children))
	for i := range children {
		child, childChanged := children[i].prune(keep)
		changed = changed || childChanged
		if child != nil {
			kept = append(kept, *child)
		}
	}
	switch {
	case len(kept) == 0:
		return nil, true
	case !changed:
		return n, false
	case len(kept) == 1:
		return &kept[0], true
	case kind == "and":
		return &FilterNode{And: kept}, true
	default:
		return &FilterNode{Or: kept}, true
	}
}

// rename replaces renamed option values in the tree's conditions, in place, and
// reports whether there were any.
func (n *FilterNode) rename(renames []OptionRename) bool {
	changed := false
	if _, children, ok := n.group(); ok {
		for i := range children {
			changed = children[i].rename(renames) || changed
		}
		return changed
	}
	switch v := n.Value.V.(type) {
	case string:
		if to, hit := renameTarget(n.Property, v, renames); hit {
			n.Value.V = to
			changed = true
		}
	case []any:
		for i, item := range v {
			s, _ := item.(string)
			if to, hit := renameTarget(n.Property, s, renames); hit {
				v[i] = to
				changed = true
			}
		}
	}
	return changed
}
