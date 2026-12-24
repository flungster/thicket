package render

// Callouts (specs/markdown.md §3.3): a blockquote whose first line is
// plain text `[!TYPE] Optional title` becomes a Callout node. The markup
// mirrors the editor's node (packages/editor/src/milkdown/callout-node.ts):
// div.thicket-callout[data-callout] with a marker row and a body. Unknown
// types render as NOTE, like the editor.

import (
	"fmt"
	stdhtml "html"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// calloutKind is the NodeKind of the Callout node.
var calloutKind = ast.NewNodeKind("Callout")

// Callout is a GitHub-alert blockquote after transformation.
type Callout struct {
	ast.BaseBlock
	// CalloutType is the normalized type: NOTE, TIP, IMPORTANT, WARNING,
	// CAUTION. Named to avoid clashing with ast.Node.Type().
	CalloutType string
	// Title is the optional title after the marker, already trimmed.
	Title string
}

// Kind implements ast.Node.Kind.
func (n *Callout) Kind() ast.NodeKind { return calloutKind }

// Dump implements ast.Node.Dump.
func (n *Callout) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{
		"Type":  n.CalloutType,
		"Title": n.Title,
	}, nil)
}

var calloutTypes = map[string]bool{
	"NOTE": true, "TIP": true, "IMPORTANT": true, "WARNING": true, "CAUTION": true,
}

// calloutMarkerRe is the editor's MARKER_RE (callout-node.ts) on the trimmed
// first line: the whole line, plain text, optional title after whitespace.
var calloutMarkerRe = regexp.MustCompile(`^\[!([A-Za-z]+)\](?:[ \t]+(.*))?$`)

// calloutTransformer rewrites callout blockquotes into Callout nodes. It
// runs after parsing, so the marker check sees the finished paragraph.
type calloutTransformer struct{}

// Transform implements parser.ASTTransformer.
func (t *calloutTransformer) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	var found []*ast.Blockquote
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			if bq, ok := n.(*ast.Blockquote); ok {
				if _, _, ok := calloutMarker(bq, reader.Source()); ok {
					found = append(found, bq)
				}
			}
		}
		return ast.WalkContinue, nil
	})
	for _, bq := range found {
		toCallout(bq, reader.Source())
	}
}

// calloutMarker reads the first line of the blockquote's first paragraph;
// it returns the parsed marker parts, or ok=false when the blockquote is an
// ordinary quote (first line not plain text, or no marker). goldmark splits
// a line into several Text nodes with the break on the node that ends it.
func calloutMarker(bq *ast.Blockquote, source []byte) (typ, title string, ok bool) {
	line, _, ok := firstLine(bq, source)
	if !ok {
		return "", "", false
	}
	return parseMarker(line)
}

// firstLine concatenates the text of the paragraph's first line; ok is
// false when a non-text node appears before the line ends.
func firstLine(bq *ast.Blockquote, source []byte) (line string, end ast.Node, ok bool) {
	first, ok := bq.FirstChild().(*ast.Paragraph)
	if !ok {
		return "", nil, false
	}
	var sb strings.Builder
	for child := first.FirstChild(); child != nil; child = child.NextSibling() {
		t, ok := child.(*ast.Text)
		if !ok {
			return "", nil, false
		}
		sb.WriteString(string(t.Segment.Value(source)))
		if t.SoftLineBreak() || t.HardLineBreak() {
			return sb.String(), child, true
		}
	}
	return sb.String(), nil, true
}

func parseMarker(line string) (typ, title string, ok bool) {
	match := calloutMarkerRe.FindStringSubmatch(strings.TrimSpace(line))
	if match == nil {
		return "", "", false
	}
	typ = strings.ToUpper(match[1])
	if !calloutTypes[typ] {
		typ = "NOTE" // unknown markers render as NOTE (markdown.md §3.3)
	}
	title = strings.TrimSpace(match[2])
	return typ, title, true
}

// toCallout replaces the blockquote with a Callout node holding its
// children, minus the marker line of the first paragraph.
func toCallout(bq *ast.Blockquote, source []byte) {
	typ, title, _ := calloutMarker(bq, source)
	callout := &Callout{CalloutType: typ, Title: title}
	parent := bq.Parent()
	if parent == nil {
		return
	}
	stripMarkerLine(bq)
	for child := bq.FirstChild(); child != nil; {
		next := child.NextSibling()
		bq.RemoveChild(bq, child)
		callout.AppendChild(callout, child)
		child = next
	}
	parent.ReplaceChild(parent, bq, callout)
}

// stripMarkerLine removes the text nodes of the marker line from the first
// paragraph, dropping the paragraph when the marker was all it held. The
// body then starts on the paragraph's next line, as in the editor.
func stripMarkerLine(bq *ast.Blockquote) {
	first, ok := bq.FirstChild().(*ast.Paragraph)
	if !ok {
		return
	}
	for child := first.FirstChild(); child != nil; {
		next := child.NextSibling()
		t, ok := child.(*ast.Text)
		if !ok {
			return // not plain text after all; leave the paragraph alone
		}
		endsLine := t.SoftLineBreak() || t.HardLineBreak()
		first.RemoveChild(first, child)
		if endsLine {
			break
		}
		child = next
	}
	if first.ChildCount() == 0 {
		bq.RemoveChild(bq, first)
	}
}

// renderCallout writes the editor's callout markup.
func (r *pageRenderer) renderCallout(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	callout := n.(*Callout)
	if entering {
		_, _ = fmt.Fprintf(w, `<div class="thicket-callout" data-callout="%s">`, callout.CalloutType)
		_, _ = fmt.Fprintf(w, `<div class="thicket-callout-marker"><span class="thicket-callout-type">%s</span>`, callout.CalloutType)
		if callout.Title != "" {
			_, _ = fmt.Fprintf(w, `<span class="thicket-callout-title">%s</span>`, stdhtml.EscapeString(callout.Title))
		}
		_, _ = w.WriteString(`</div><div class="thicket-callout-body">`)
		return ast.WalkContinue, nil
	}
	_, _ = w.WriteString(`</div></div>` + "\n")
	return ast.WalkSkipChildren, nil
}
