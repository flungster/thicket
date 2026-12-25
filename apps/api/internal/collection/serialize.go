// serialize.go — the `thicket.collection` front-matter node (markdown.md
// §2.1, §6): a collection page's export file carries its schema and its
// views, each view with its id so the importer can remap `thicket-view`
// blocks. This file only moves those documents between JSON (what the
// database stores) and YAML (what a page file holds); it never validates
// beyond the shape — the importer runs ParseSchema and ParseViewDefinition.
//
// Key order survives the round trip: JSON documents convert through an
// ordered walk of the JSON token stream, and back out of the YAML node
// tree, so serialize → parse yields byte-identical JSON (M5-T09).

package collection

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

// ExportedView is one view inside the `thicket.collection` node. Version is
// not exported; the id is, so the importer can remap embeds to it.
type ExportedView struct {
	ID         string
	Name       string
	Type       string
	Definition json.RawMessage
}

// MarshalCollection renders the schema and the views as the value of the
// `collection:` key: a mapping with `schema` and `views`, where the schema
// and every definition are embedded as key-order-preserving YAML.
func MarshalCollection(schema json.RawMessage, views []ExportedView) (*yaml.Node, error) {
	if len(schema) == 0 {
		schema = json.RawMessage(`{}`)
	}
	schemaNode, err := jsonToYAML(schema)
	if err != nil {
		return nil, fmt.Errorf("collection schema: %w", err)
	}

	viewNodes := make([]*yaml.Node, 0, len(views))
	for i, v := range views {
		if v.ID == "" {
			return nil, fmt.Errorf("views[%d]: id is required", i)
		}
		def := v.Definition
		if len(def) == 0 {
			def = json.RawMessage(`{}`)
		}
		defNode, err := jsonToYAML(def)
		if err != nil {
			return nil, fmt.Errorf("views[%d] definition: %w", i, err)
		}
		viewNodes = append(viewNodes, &yaml.Node{
			Kind: yaml.MappingNode,
			Tag:  "!!map",
			Content: []*yaml.Node{
				keyScalar("id"), textScalar(v.ID),
				keyScalar("name"), textScalar(v.Name),
				keyScalar("type"), textScalar(v.Type),
				keyScalar("definition"),
				defNode,
			},
		})
	}

	return &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			keyScalar("schema"), schemaNode,
			keyScalar("views"),
			{Kind: yaml.SequenceNode, Tag: "!!seq", Content: viewNodes},
		},
	}, nil
}

// ParseCollection is MarshalCollection's inverse: it reads the `collection:`
// node and returns the schema JSON and the views, byte-identical to what was
// marshalled for a well-formed document.
func ParseCollection(node *yaml.Node) (json.RawMessage, []ExportedView, error) {
	mapping, err := mappingNode(node, "collection")
	if err != nil {
		return nil, nil, err
	}
	fields, err := fieldsOf(mapping)
	if err != nil {
		return nil, nil, err
	}
	schemaNode, ok := fields["schema"]
	if !ok {
		return nil, nil, fmt.Errorf("collection: schema is required")
	}
	schema, err := yamlToJSON(schemaNode)
	if err != nil {
		return nil, nil, fmt.Errorf("collection schema: %w", err)
	}

	views := []ExportedView{}
	viewsNode, ok := fields["views"]
	if ok {
		if viewsNode.Kind != yaml.SequenceNode {
			return nil, nil, fmt.Errorf("collection: views must be a list")
		}
		for i, item := range viewsNode.Content {
			view, err := parseViewNode(item, i)
			if err != nil {
				return nil, nil, err
			}
			views = append(views, view)
		}
	}
	return schema, views, nil
}

func parseViewNode(node *yaml.Node, i int) (ExportedView, error) {
	var out ExportedView
	mapping, err := mappingNode(node, fmt.Sprintf("views[%d]", i))
	if err != nil {
		return out, err
	}
	fields, err := fieldsOf(mapping)
	if err != nil {
		return out, err
	}
	id, err := scalarText(fields["id"], fmt.Sprintf("views[%d] id", i), true)
	if err != nil {
		return out, err
	}
	out.ID = id
	name, err := scalarText(fields["name"], fmt.Sprintf("views[%d] name", i), true)
	if err != nil {
		return out, err
	}
	out.Name = name
	viewType, err := scalarText(fields["type"], fmt.Sprintf("views[%d] type", i), true)
	if err != nil {
		return out, err
	}
	out.Type = viewType
	def, ok := fields["definition"]
	if !ok {
		out.Definition = json.RawMessage(`{}`)
		return out, nil
	}
	raw, err := yamlToJSON(def)
	if err != nil {
		return out, fmt.Errorf("views[%d] definition: %w", i, err)
	}
	out.Definition = raw
	return out, nil
}

// --- the ordered JSON ⇄ YAML conversion ---

// jsonToYAML converts a JSON document to a YAML node, keeping key order and
// number literals.
func jsonToYAML(raw []byte) (*yaml.Node, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	node, err := valueNode(dec, tok)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing content after the JSON value")
	}
	return node, nil
}

func valueNode(dec *json.Decoder, tok json.Token) (*yaml.Node, error) {
	switch t := tok.(type) {
	case json.Delim:
		if t == '{' {
			return objectNode(dec)
		}
		return arrayNode(dec)
	case string:
		return &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Value: t,
			Style: yaml.DoubleQuotedStyle,
		}, nil
	case json.Number:
		tag := "!!float"
		if isIntLiteral(t.String()) {
			tag = "!!int"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: t.String()}, nil
	case bool:
		return &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!bool",
			Value: strconv.FormatBool(t),
		}, nil
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, nil
	}
	return nil, fmt.Errorf("unsupported JSON value %v", tok)
}

func objectNode(dec *json.Decoder) (*yaml.Node, error) {
	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, fmt.Errorf("object key must be a string")
		}
		valTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		val, err := valueNode(dec, valTok)
		if err != nil {
			return nil, err
		}
		node.Content = append(node.Content, keyScalar(key), val)
	}
	if _, err := dec.Token(); err != nil { // closing }
		return nil, err
	}
	return node, nil
}

func arrayNode(dec *json.Decoder) (*yaml.Node, error) {
	node := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for dec.More() {
		valTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		val, err := valueNode(dec, valTok)
		if err != nil {
			return nil, err
		}
		node.Content = append(node.Content, val)
	}
	if _, err := dec.Token(); err != nil { // closing ]
		return nil, err
	}
	return node, nil
}

func isIntLiteral(s string) bool {
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}

// yamlToJSON is jsonToYAML's inverse: an ordered, byte-stable rendering of
// the node tree as JSON. Only the scalars this package writes (str, int,
// float, bool, null) are accepted; anything else is an error.
func yamlToJSON(node *yaml.Node) (json.RawMessage, error) {
	var sb strings.Builder
	if err := writeJSON(&sb, node); err != nil {
		return nil, err
	}
	return json.RawMessage(sb.String()), nil
}

func writeJSON(sb *strings.Builder, n *yaml.Node) error {
	if n == nil {
		return fmt.Errorf("empty node")
	}
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) != 1 {
			return fmt.Errorf("document must hold one node")
		}
		return writeJSON(sb, n.Content[0])
	}
	switch n.Kind {
	case yaml.MappingNode:
		sb.WriteByte('{')
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Kind != yaml.ScalarNode {
				return fmt.Errorf("object key must be a scalar")
			}
			keyJSON, err := json.Marshal(key.Value)
			if err != nil {
				return err
			}
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.Write(keyJSON)
			sb.WriteByte(':')
			if err := writeJSON(sb, n.Content[i+1]); err != nil {
				return err
			}
		}
		sb.WriteByte('}')
		return nil
	case yaml.SequenceNode:
		sb.WriteByte('[')
		for i, item := range n.Content {
			if i > 0 {
				sb.WriteByte(',')
			}
			if err := writeJSON(sb, item); err != nil {
				return err
			}
		}
		sb.WriteByte(']')
		return nil
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!str":
			encoded, err := json.Marshal(n.Value)
			if err != nil {
				return err
			}
			sb.Write(encoded)
		case "!!int", "!!float", "!!bool":
			sb.WriteString(n.Value)
		case "!!null":
			sb.WriteString("null")
		default:
			return fmt.Errorf("unsupported YAML tag %q", n.Tag)
		}
		return nil
	}
	return fmt.Errorf("unsupported YAML kind %d", n.Kind)
}

// --- small node helpers ---

// keyScalar is a mapping key: plain, always a string.
func keyScalar(text string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: text}
}

// textScalar is a string value, double-quoted so a value that looks like
// another YAML scalar ("true", "null", "3") survives the round trip.
func textScalar(text string) *yaml.Node {
	return &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!str",
		Value: text,
		Style: yaml.DoubleQuotedStyle,
	}
}

func mappingNode(n *yaml.Node, what string) (*yaml.Node, error) {
	if n == nil {
		return nil, fmt.Errorf("%s: node is required", what)
	}
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) != 1 {
			return nil, fmt.Errorf("%s: document must hold one node", what)
		}
		n = n.Content[0]
	}
	if n.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: must be a mapping", what)
	}
	return n, nil
}

// fieldsOf flattens a mapping node into key → value nodes, last duplicate
// key winning.
func fieldsOf(mapping *yaml.Node) (map[string]*yaml.Node, error) {
	out := map[string]*yaml.Node{}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		key := mapping.Content[i]
		if key.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("object key must be a scalar")
		}
		out[key.Value] = mapping.Content[i+1]
	}
	return out, nil
}

func scalarText(n *yaml.Node, what string, required bool) (string, error) {
	if n == nil {
		if required {
			return "", fmt.Errorf("%s is required", what)
		}
		return "", nil
	}
	if n.Kind != yaml.ScalarNode || (n.Tag != "!!str" && n.Tag != "!!null") {
		return "", fmt.Errorf("%s must be a string", what)
	}
	if n.Tag == "!!null" {
		if required {
			return "", fmt.Errorf("%s is required", what)
		}
		return "", nil
	}
	return n.Value, nil
}
