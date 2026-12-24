package markdown

// The goldmark extension: an inline parser for [[wiki links]] and ![[embeds]]
// (specs/markdown.md §3.1, §3.2) and a fenced-block parser for
// ```thicket-view (specs/markdown.md §3.5). Everything else parses exactly
// as stock CommonMark, so links inside code spans and code blocks never
// reach the AST as WikiLink nodes.

import (
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Extender returns the Thicket goldmark extension. Renderers (the share
// pages, specs/markdown.md §5) build their own goldmark instances from it so
// parsing stays the one dialect the editor and the server agree on.
func Extender() goldmark.Extender { return extender{} }

// extender registers the Thicket parsers with a goldmark Markdown.
type extender struct{}

// Extend implements goldmark.Extender.
func (extender) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(
		// Before the default fenced-code parser (700) so ```thicket-view
		// opens a ThicketView; other fences fall through to it.
		parser.WithBlockParsers(util.Prioritized(&viewFenceParser{fallback: parser.NewFencedCodeBlockParser()}, 650)),
		// After code spans (100), before links (200): [[ wins over [.
		parser.WithInlineParsers(util.Prioritized(&wikiLinkParser{}, 150)),
	)
}

// wikiLinkParser parses [[content]] and ![[content]] on one line. The
// content may not contain brackets (specs/markdown.md §3.1: the editor
// escapes them with Unicode lookalikes), so a stray "[" or "]" before the
// closing "]]" means this is not a link.
type wikiLinkParser struct{}

// Trigger implements parser.InlineParser.Trigger.
func (p *wikiLinkParser) Trigger() []byte { return []byte{'[', '!'} }

// Parse implements parser.InlineParser.Parse.
func (p *wikiLinkParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	src := block.Source()
	_, seg := block.Position()
	off := seg.Start
	if off >= len(src) {
		return nil
	}
	// A character-by-character retry must not turn the inner [[ of
	// [[[nested]] into a link: the content may not start right after a
	// bracket (specs/markdown.md §3.1).
	if off > 0 && src[off-1] == '[' {
		return nil
	}
	embed := false
	var start int
	if src[off] == '!' {
		if off+2 >= len(src) || src[off+1] != '[' || src[off+2] != '[' {
			return nil
		}
		embed = true
		start = off + 3 // content follows "![[", not "[["
	} else if src[off] != '[' || off+1 >= len(src) || src[off+1] != '[' {
		return nil
	} else {
		start = off + 2
	}

	// Find the closing "]]" on this line.
	end := -1
	for i := start; i < len(src); i++ {
		switch src[i] {
		case '\n':
			return nil // wiki links do not span lines
		case '[':
			return nil // a nested opener: not a link
		case ']':
			if i+1 >= len(src) || src[i+1] != ']' {
				return nil // a stray closer: not a link
			}
			end = i
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return nil
	}
	content := strings.TrimSpace(string(src[start:end]))
	if content == "" {
		return nil
	}
	block.Advance(end + 2 - off)
	return &WikiLink{Embed: embed, Content: content, Offset: start - 2}
}

// viewFenceKey remembers that the open block is ours, not the fallback's.
var viewFenceKey = parser.NewContextKey()

// viewFence tracks the open ```thicket-view fence.
type viewFence struct {
	char   byte
	indent int
	length int
	node   *ThicketView
}

// viewFenceParser opens ```thicket-view fences as ThicketView nodes and
// delegates every other fenced block to the default fenced-code parser.
type viewFenceParser struct {
	fallback parser.BlockParser
}

// Trigger implements parser.BlockParser.Trigger.
func (p *viewFenceParser) Trigger() []byte { return []byte{'`', '~'} }

// Open implements parser.BlockParser.Open.
func (p *viewFenceParser) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, _ := reader.PeekLine()
	pos := pc.BlockOffset()
	if pos < 0 || (line[pos] != '`' && line[pos] != '~') {
		return nil, parser.NoChildren
	}
	char := line[pos]
	i := pos
	for i < len(line) && line[i] == char {
		i++
	}
	if i-pos < 3 || !isThicketViewInfo(line[i:]) {
		return p.fallback.Open(parent, reader, pc)
	}
	node := NewThicketView()
	pc.Set(viewFenceKey, &viewFence{char: char, indent: pos, length: i - pos, node: node})
	return node, parser.NoChildren
}

// isThicketViewInfo reports whether the fence info string is exactly
// "thicket-view".
func isThicketViewInfo(rest []byte) bool {
	return strings.TrimSpace(string(rest)) == "thicket-view"
}

// Continue implements parser.BlockParser.Continue.
func (p *viewFenceParser) Continue(node ast.Node, reader text.Reader, pc parser.Context) parser.State {
	f, ok := pc.Get(viewFenceKey).(*viewFence)
	if !ok || f.node != node {
		return p.fallback.Continue(node, reader, pc)
	}
	line, segment := reader.PeekLine()
	// A closing fence: at least as long as the opening one, blank after it.
	if w, pos := util.IndentWidth(line, reader.LineOffset()); w < 4 {
		i := pos
		for i < len(line) && line[i] == f.char {
			i++
		}
		if i-pos >= f.length && util.IsBlank(line[i:]) {
			reader.AdvanceToEOL()
			return parser.Close
		}
	}
	pos, padding := util.IndentPositionPadding(line, reader.LineOffset(), segment.Padding, f.indent)
	if pos < 0 {
		pos = max(0, util.FirstNonSpacePosition(line)) - segment.Padding
		padding = 0
	}
	seg := text.NewSegmentPadding(segment.Start+pos, segment.Stop, padding)
	f.node.Content = append(f.node.Content, strings.TrimRight(string(seg.Value(reader.Source())), "\r"))
	reader.AdvanceToEOL()
	return parser.Continue | parser.NoChildren
}

// Close implements parser.BlockParser.Close.
func (p *viewFenceParser) Close(node ast.Node, reader text.Reader, pc parser.Context) {
	if f, ok := pc.Get(viewFenceKey).(*viewFence); ok && f.node == node {
		pc.Set(viewFenceKey, nil)
		return
	}
	p.fallback.Close(node, reader, pc)
}

// CanInterruptParagraph implements parser.BlockParser.CanInterruptParagraph.
func (p *viewFenceParser) CanInterruptParagraph() bool { return true }

// CanAcceptIndentedLine implements parser.BlockParser.CanAcceptIndentedLine.
func (p *viewFenceParser) CanAcceptIndentedLine() bool { return false }
