package markdown

// Plain-text excerpt of a page body (specs/api.md §2.3 GET
// /spaces/{spaceId}/recent, v1.2): the body without Markdown syntax. Text
// nodes are kept; code blocks, HTML and embeds are skipped, and a page link
// contributes its display text, never its target id. Whitespace is
// collapsed and the result cut to maxRunes runes on a rune boundary.

import (
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// Excerpt returns the start of body as plain text: at most maxRunes runes,
// whitespace collapsed, empty when the body has no visible text.
func Excerpt(body string, maxRunes int) string {
	source := []byte(body)
	doc := md.Parser().Parse(text.NewReader(source))
	var sb strings.Builder
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *WikiLink:
			if node.Embed {
				// An embed pulls in another page's content; the excerpt
				// shows nothing for it (specs/markdown.md §3.2).
				return ast.WalkSkipChildren, nil
			}
			// The display text as written, never the target id
			// (specs/markdown.md §3.1). The source's own spaces around the
			// link stay in the neighbouring text nodes.
			title, _ := ParseWikiContent(node.Content)
			sb.WriteString(title)
			return ast.WalkSkipChildren, nil
		case *ast.Text:
			sb.Write(node.Segment.Value(source))
			// A line break inside a paragraph is a space in prose.
			if node.SoftLineBreak() || node.HardLineBreak() {
				sb.WriteString(" ")
			}
			return ast.WalkContinue, nil
		}
		switch n.Kind() {
		case ast.KindFencedCodeBlock, ast.KindCodeBlock, ast.KindHTMLBlock,
			ast.KindRawHTML, KindThicketView:
			// Code, raw HTML and the collection-view fence are not prose.
			return ast.WalkSkipChildren, nil
		}
		// Blocks are separated by a space; the collapse folds any run.
		if n.Type() == ast.TypeBlock && sb.Len() > 0 {
			sb.WriteString(" ")
		}
		return ast.WalkContinue, nil
	})
	return collapseCut(sb.String(), maxRunes)
}

// collapseCut folds runs of whitespace to single spaces, trims, and cuts
// to at most maxRunes runes on a rune boundary.
func collapseCut(s string, maxRunes int) string {
	joined := strings.Join(strings.Fields(s), " ")
	runes := []rune(joined)
	if len(runes) > maxRunes {
		joined = string(runes[:maxRunes])
	}
	return joined
}
