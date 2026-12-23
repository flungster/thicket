package markdown

// AST nodes for the Thicket link syntax (specs/markdown.md §3.1, §3.2,
// §3.5), produced by the goldmark extension in extension.go.

import (
	"fmt"
	"strings"

	"github.com/yuin/goldmark/ast"
)

// WikiLink is an inline [[link]] or ![[embed]]. Content holds the raw text
// between the brackets exactly as written; interpretation (Obsidian alias,
// target UUID) happens at extraction time so the tree keeps the source text.
type WikiLink struct {
	ast.BaseInline
	// Embed is true for the ![[...]] form.
	Embed bool
	// Content is the raw text between [[ and ]].
	Content string
	// Offset is where the opening [[ sits in the source.
	Offset int
}

// KindWikiLink is the NodeKind of the WikiLink node.
var KindWikiLink = ast.NewNodeKind("WikiLink")

// Kind implements ast.Node.Kind.
func (n *WikiLink) Kind() ast.NodeKind { return KindWikiLink }

// Dump implements ast.Node.Dump.
func (n *WikiLink) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{
		"Embed":   fmt.Sprintf("%v", n.Embed),
		"Content": fmt.Sprintf("%q", n.Content),
	}, nil)
}

// Text implements ast.Node.Text.
func (n *WikiLink) Text(source []byte) []byte { return []byte(n.Content) }

// ThicketView is a ```thicket-view fence (specs/markdown.md §3.5): an
// embedded collection view that other renderers show as code. Content holds
// the fence body lines without the fence markers or indentation.
type ThicketView struct {
	ast.BaseBlock
	// Content is the fence body, one entry per line.
	Content []string
}

// KindThicketView is the NodeKind of the ThicketView node.
var KindThicketView = ast.NewNodeKind("ThicketView")

// Kind implements ast.Node.Kind.
func (n *ThicketView) Kind() ast.NodeKind { return KindThicketView }

// IsRaw implements ast.Node.IsRaw: the body is Thicket syntax, never HTML.
func (n *ThicketView) IsRaw() bool { return true }

// Dump implements ast.Node.Dump.
func (n *ThicketView) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{
		"Content": fmt.Sprintf("%q", n.Content),
	}, nil)
}

// Text implements ast.Node.Text.
func (n *ThicketView) Text(source []byte) []byte {
	return []byte(strings.Join(n.Content, "\n"))
}

// NewThicketView returns an empty ThicketView node.
func NewThicketView() *ThicketView { return &ThicketView{} }
