// Package frontmatter implements the page file format of specs/markdown.md
// §2: a page file is optional "---"-fenced YAML front-matter followed by the
// Markdown body. Front-matter must be a YAML mapping and parse to JSON-safe
// values only; property edits (Patch) preserve comments, key order and
// untouched lines byte-for-byte where possible.
package frontmatter

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

// ErrNotMapping is returned when the front-matter is not a YAML mapping.
var ErrNotMapping = errors.New("front-matter must be a YAML mapping")

// Split divides a page file into front-matter and body (specs/markdown.md
// §2). If the first line is exactly "---", the front-matter runs until the
// next line that is exactly "---" or "..."; fm is the byte-exact text
// between the fences and body is everything after the closing fence's
// newline. Otherwise both are empty and the whole file is the body.
func Split(file string) (fm, body string) {
	rest, ok := strings.CutPrefix(file, "---\n")
	if !ok {
		return "", file
	}
	var lines []string
	for {
		line, remainder, found := strings.Cut(rest, "\n")
		if line == "---" || line == "..." {
			if !found {
				return strings.Join(lines, "\n"), ""
			}
			return strings.Join(lines, "\n"), remainder
		}
		if !found {
			// No closing fence: not front-matter after all.
			return "", file
		}
		lines = append(lines, line)
		rest = remainder
	}
}

// Join is the inverse of Split: a fenced file when fm is non-empty, the bare
// body otherwise.
func Join(fm, body string) string {
	if fm == "" {
		return body
	}
	return "---\n" + fm + "\n---\n" + body
}

// Parse converts front-matter text to a JSON-safe map. An empty mapping (or
// empty text) yields an empty map. Non-mapping documents, anchors/aliases,
// merge keys, custom tags and non-JSON-representable values are errors;
// YAML dates and timestamps are kept as ISO strings.
func Parse(fm string) (map[string]any, error) {
	root, err := parseRoot(fm)
	if err != nil {
		return nil, err
	}
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%w", ErrNotMapping)
	}
	value, err := nodeToValue(root)
	if err != nil {
		return nil, err
	}
	m, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w", ErrNotMapping)
	}
	return m, nil
}

// parseRoot decodes fm into its root node. Empty text gives an empty
// mapping node so Patch can build up from nothing.
func parseRoot(fm string) (*yaml.Node, error) {
	if strings.TrimSpace(fm) == "" {
		return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(fm), &doc); err != nil {
		return nil, fmt.Errorf("parse front-matter: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, fmt.Errorf("%w", ErrNotMapping)
	}
	return doc.Content[0], nil
}

// nodeToValue converts a YAML node tree to JSON-safe Go values
// (map[string]any, []any, string, int64, float64, bool, nil).
func nodeToValue(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.MappingNode:
		m := make(map[string]any, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			key, value := n.Content[i], n.Content[i+1]
			if key.Kind != yaml.ScalarNode || key.Tag != "!!str" {
				return nil, fmt.Errorf("property keys must be plain strings (line %d)", key.Line)
			}
			if key.Tag == "!!merge" || key.Value == "<<" {
				return nil, fmt.Errorf("merge keys are not allowed (line %d)", key.Line)
			}
			v, err := nodeToValue(value)
			if err != nil {
				return nil, err
			}
			m[key.Value] = v
		}
		return m, nil
	case yaml.SequenceNode:
		s := make([]any, 0, len(n.Content))
		for _, item := range n.Content {
			v, err := nodeToValue(item)
			if err != nil {
				return nil, err
			}
			s = append(s, v)
		}
		return s, nil
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!str":
			return n.Value, nil
		case "!!int":
			i, err := strconv.ParseInt(n.Value, 0, 64)
			if err != nil {
				return nil, fmt.Errorf("integer out of range: %s (line %d)", n.Value, n.Line)
			}
			return i, nil
		case "!!float":
			f, err := strconv.ParseFloat(n.Value, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid float: %s (line %d)", n.Value, n.Line)
			}
			return f, nil
		case "!!bool":
			b, err := strconv.ParseBool(strings.ToLower(n.Value))
			if err != nil {
				return nil, fmt.Errorf("invalid bool: %s (line %d)", n.Value, n.Line)
			}
			return b, nil
		case "!!null":
			return nil, nil
		case "!!timestamp", "!!date":
			// Dates stay ISO strings (specs/markdown.md §2).
			return n.Value, nil
		default:
			return nil, fmt.Errorf("value is not JSON-representable (tag %s, line %d)", n.Tag, n.Line)
		}
	case yaml.AliasNode:
		return nil, fmt.Errorf("anchors and aliases are not allowed (line %d)", n.Line)
	default:
		return nil, fmt.Errorf("unexpected YAML node kind %d (line %d)", n.Kind, n.Line)
	}
}

// Patch applies property edits to front-matter text (specs/markdown.md §2.2):
// set replaces or adds top-level keys, unset removes them. Keys that are not
// touched keep their order and comments. The node-based path re-encodes the
// YAML tree; when the encoder cannot reproduce the original formatting byte
// for byte, Patch falls back to appending/removing whole "key: value" lines.
func Patch(fm string, set map[string]any, unset []string) (string, error) {
	root, err := parseRoot(fm)
	if err != nil {
		return "", err
	}
	if root.Kind != yaml.MappingNode {
		return "", fmt.Errorf("%w", ErrNotMapping)
	}

	encoded, ok, err := patchNodes(fm, root, set, unset)
	if err != nil {
		return "", err
	}
	if ok {
		return encoded, nil
	}
	return patchText(fm, set, unset)
}

// patchNodes performs the node-tree edit and re-encodes. It reports
// ok=false when re-encoding would alter lines that were not touched (the
// round-trip of the untouched tree differs from the input), so the caller
// can fall back to the textual path.
func patchNodes(fm string, root *yaml.Node, set map[string]any, unset []string) (string, bool, error) {
	// Sanity check the encoder against the untouched tree first.
	roundTrip, err := encodeNode(root)
	if err != nil {
		return "", false, err
	}
	if roundTrip != fm {
		return "", false, nil
	}

	for _, key := range unset {
		deleteKey(root, key)
	}
	if len(root.Content) == 0 && len(set) == 0 {
		// Everything removed: no front-matter left, not an empty mapping.
		return "", true, nil
	}
	for _, key := range sortedKeys(set) {
		node, err := valueToNode(set[key])
		if err != nil {
			return "", false, err
		}
		setKey(root, key, node)
	}

	out, err := encodeNode(root)
	if err != nil {
		return "", false, err
	}
	return out, true, nil
}

func encodeNode(root *yaml.Node) (string, error) {
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return "", fmt.Errorf("encode front-matter: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("encode front-matter: %w", err)
	}
	return b.String(), nil
}

// encodeValue marshals a JSON-safe value with two-space indentation.
func encodeValue(v any) (string, error) {
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		return "", fmt.Errorf("encode property: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("encode property: %w", err)
	}
	return b.String(), nil
}

func deleteKey(root *yaml.Node, key string) {
	content := root.Content
	for i := 0; i < len(content); i += 2 {
		if content[i].Value == key {
			root.Content = append(content[:i:i], content[i+2:]...)
			return
		}
	}
}

func setKey(root *yaml.Node, key string, node *yaml.Node) {
	content := root.Content
	for i := 0; i < len(content); i += 2 {
		if content[i].Value == key {
			// Replace in place; the key keeps its position and comments.
			replacement := *node
			replacement.HeadComment = content[i+1].HeadComment
			content[i+1] = &replacement
			return
		}
	}
	keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	root.Content = append(root.Content, keyNode, node)
}

// valueToNode encodes a JSON-safe Go value as a YAML node.
func valueToNode(v any) (*yaml.Node, error) {
	if err := validateValue(v); err != nil {
		return nil, err
	}
	b, err := yaml.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode property: %w", err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("encode property: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, errors.New("encode property: unexpected output")
	}
	return doc.Content[0], nil
}

// validateValue rejects values that have no JSON representation.
func validateValue(v any) error {
	switch t := v.(type) {
	case nil, bool, string, int, int64, float64:
		return nil
	case []any:
		for _, item := range t {
			if err := validateValue(item); err != nil {
				return err
			}
		}
		return nil
	case map[string]any:
		for _, item := range t {
			if err := validateValue(item); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("property value of type %T is not JSON-representable", v)
	}
}

// patchText is the fallback for inputs the encoder cannot round-trip:
// remove whole key blocks, then append the new values as "key: value"
// lines at the end. Comments inside removed blocks are lost; that is the
// documented trade-off (specs/markdown.md §2.2).
func patchText(fm string, set map[string]any, unset []string) (string, error) {
	var lines []string
	if fm != "" {
		lines = strings.Split(fm, "\n")
	}
	kept := make([]string, 0, len(lines))
	for i := 0; i < len(lines); {
		if key, ok := topLevelKey(lines[i]); ok && contains(unset, key) {
			// Drop this line and the block's continuation lines.
			i = dropBlock(lines, i)
			continue
		}
		kept = append(kept, lines[i])
		i++
	}
	for len(kept) > 0 && kept[len(kept)-1] == "" {
		kept = kept[:len(kept)-1]
	}
	for _, key := range sortedKeys(set) {
		text, err := encodeValue(map[string]any{key: set[key]})
		if err != nil {
			return "", fmt.Errorf("encode property %s: %w", key, err)
		}
		kept = append(kept, strings.TrimRight(text, "\n"))
	}
	if len(kept) == 0 {
		return "", nil
	}
	return strings.Join(kept, "\n") + "\n", nil
}

// topLevelKey reports whether the line is a top-level "key:" entry.
func topLevelKey(line string) (string, bool) {
	if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
		return "", false
	}
	key, _, ok := strings.Cut(line, ":")
	if !ok || key == "" || strings.ContainsAny(key, " \t") {
		return "", false
	}
	return key, true
}

// dropBlock consumes the top-level key at lines[i] and its continuation
// lines, returning the index of the next unconsumed line. A run of blank
// and column-0 comment lines ends the block: such lines document the key
// that follows, and MD§2 requires untouched lines to stay byte-identical.
// The run is part of the value only when more indented lines follow it.
func dropBlock(lines []string, i int) int {
	i++ // the key line itself
	for i < len(lines) {
		line := lines[i]
		if line == "" || strings.HasPrefix(line, "#") {
			j := i
			for j < len(lines) && (lines[j] == "" || strings.HasPrefix(lines[j], "#")) {
				j++
			}
			if j >= len(lines) || !isIndented(lines[j]) {
				break // trailing run: it belongs to what comes next
			}
			i = j // interior run: part of the value, consume it too
			continue
		}
		if !isIndented(line) {
			break
		}
		i++
	}
	return i
}

// isIndented reports whether the line is a continuation (indented) line of
// the previous top-level key.
func isIndented(line string) bool {
	return line != "" && (line[0] == ' ' || line[0] == '\t')
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
