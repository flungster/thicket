// Package render turns a page's Markdown into sanitized HTML for
// server-side rendering (specs/markdown.md §5): goldmark with GFM and the
// Thicket extension, Thicket syntax (wiki links, embeds, callouts, view
// fences) resolved through hooks the caller supplies, Chroma highlighting
// with CSS classes, and one bluemonday UGC pass at the end. The share
// pages (specs/api.md §2.8) are the first consumer; the HTML export and
// embeds reuse the same pipeline.
package render

import (
	"bytes"
	"context"
	"fmt"
	stdhtml "html"
	"html/template"
	"log/slog"
	"regexp"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/google/uuid"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	gmtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/flungster/thicket/apps/api/internal/markdown"
)

// Options tune one page render. Every hook is optional; a nil hook means
// the caller has no scope information, and the render is conservative:
// resolved page links lose their href and embeds become placeholders.
type Options struct {
	// ShareBase is the URL prefix of the share the page renders under,
	// e.g. "/share/<token>". It anchors page links and the rewritten
	// attachment URLs. Empty renders without a share context.
	ShareBase string
	// Visible reports whether a page may be linked or embedded: the
	// published subtree (specs/api.md §2.8).
	Visible func(ctx context.Context, pageID uuid.UUID) bool
	// ResolveTitle resolves an unresolved [[Title]] (specs/markdown.md
	// §3.1) within the caller's scope; nil leaves them unresolved.
	ResolveTitle func(ctx context.Context, title string) (uuid.UUID, bool)
	// EmbedBody renders the target of a ![[embed]] (specs/markdown.md
	// §3.2). The ctx carries the embed depth; the returned HTML is
	// inserted as-is (the final sanitize pass covers it either way).
	EmbedBody func(ctx context.Context, pageID uuid.UUID, depth int) (string, bool)
	// Budget caps embed expansion within one request (specs/markdown.md
	// §3.2, R5-F14): the first embed of a target renders it and later
	// ones reuse that HTML; embeds past the count limit, or whose output
	// would not fit in the size limit, show the placeholder. Nil expands
	// every embed as it is fetched and applies no limits; share pages
	// wire one per request (servePage).
	Budget *EmbedBudget
}

// EmbedBudget caps embed expansion within one request (specs/markdown.md
// §3.2, R5-F14): each target is fetched and rendered once per request
// with the result reused, a page expands at most MaxEmbedsPerPage embeds
// and their total output stays within MaxEmbeddedBytes; an embed past
// either limit renders as the unavailable placeholder. Start one per
// request with NewEmbedBudget and share it across that request's renders.
type EmbedBudget struct {
	rendered map[uuid.UUID]cachedEmbed
	count    int // embed nodes expanded so far, cache hits included
	size     int // total embedded output so far, in bytes
}

// cachedEmbed is what one embed target cost this request: whether it can
// be embedded at all, and the HTML to reuse from then on.
type cachedEmbed struct {
	html string
	ok   bool
}

// MaxEmbedsPerPage is the most embeds one page expands (specs/markdown.md
// §3.2, R5-F14).
const MaxEmbedsPerPage = 100

// MaxEmbeddedBytes is the most embedded output one page writes
// (specs/markdown.md §3.2, R5-F14).
const MaxEmbeddedBytes = 5 << 20

// NewEmbedBudget starts a fresh embed budget for one request.
func NewEmbedBudget() *EmbedBudget {
	return &EmbedBudget{rendered: map[uuid.UUID]cachedEmbed{}}
}

// Render returns the HTML for target, fetching it only on its first sight
// within this request; later embeds of the same target reuse that HTML. It
// reports false when this embed is over either limit — MaxEmbedsPerPage
// expanded, or the output would not fit in MaxEmbeddedBytes — so a
// placeholder is shown instead. A failed fetch is cached too: one target
// costs the hook at most one call per request.
func (b *EmbedBudget) Render(target uuid.UUID, fetch func() (string, bool)) (string, bool) {
	if b.count >= MaxEmbedsPerPage {
		return "", false // the page spent its embed budget (§3.2)
	}
	cached, seen := b.rendered[target]
	if !seen {
		html, ok := fetch()
		cached = cachedEmbed{html: html, ok: ok}
		b.rendered[target] = cached // one fetch and render per target, per request
	}
	if !cached.ok || b.size+len(cached.html) > MaxEmbeddedBytes {
		return "", false // out of scope, or the rest would not fit (§3.2)
	}
	b.count++
	b.size += len(cached.html)
	return cached.html, true
}

// depthKey tracks how many embeds deep a render is; §3.2 allows one level.
type depthKey struct{}

// HTML renders body to a sanitized HTML fragment.
func HTML(ctx context.Context, body string, opts Options) (template.HTML, error) {
	depth, _ := ctx.Value(depthKey{}).(int)
	if depth >= 1 {
		// One level deep, no recursion (specs/markdown.md §3.2).
		opts.EmbedBody = nil
	}
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM, markdown.Extender()),
		goldmark.WithParserOptions(
			parser.WithASTTransformers(
				util.Prioritized(&calloutTransformer{}, 100),
				util.Prioritized(&fileLinkTransformer{base: opts.ShareBase}, 100),
			),
		),
		goldmark.WithRendererOptions(
			renderer.WithNodeRenderers(util.Prioritized(&pageRenderer{ctx: ctx, opts: opts}, 500)),
		),
	)
	var buf bytes.Buffer
	if err := md.Convert([]byte(body), &buf); err != nil {
		return "", fmt.Errorf("markdown convert: %w", err)
	}
	return template.HTML(sanitize(buf.String())), nil
}

// pageRenderer renders the Thicket-specific nodes. It is built per render
// because the hooks carry the request context.
type pageRenderer struct {
	ctx  context.Context
	opts Options
}

// RegisterFuncs implements renderer.NodeRenderer.
func (r *pageRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(markdown.KindWikiLink, r.renderWikiLink)
	reg.Register(markdown.KindThicketView, r.renderThicketView)
	reg.Register(calloutKind, r.renderCallout)
	reg.Register(ast.KindFencedCodeBlock, r.renderFencedCode)
	reg.Register(ast.KindHTMLBlock, r.renderHTMLBlock)
	reg.Register(ast.KindRawHTML, r.renderRawHTML)
}

// renderWikiLink renders [[link]] and ![[embed]] (specs/markdown.md §3.1,
// §3.2). A link into the subtree is an anchor; a link outside it is its
// plain text with no href and no id (specs/api.md §2.8); an unresolved one
// is a wikilink-missing span (specs/markdown.md §5).
func (r *pageRenderer) renderWikiLink(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	link := n.(*markdown.WikiLink)
	title, target := markdown.ParseWikiContent(link.Content)
	if link.Embed {
		r.renderEmbed(w, target)
		return ast.WalkSkipChildren, nil
	}
	if target == nil && r.opts.ResolveTitle != nil {
		if id, ok := r.opts.ResolveTitle(r.ctx, title); ok {
			target = &id
		}
	}
	escaped := stdhtml.EscapeString(title)
	if target != nil && r.opts.ShareBase != "" && r.visible(*target) {
		_, _ = fmt.Fprintf(w, `<a class="wikilink" href="%s/p/%s">%s</a>`,
			r.opts.ShareBase, target, escaped)
	} else if target == nil {
		_, _ = fmt.Fprintf(w, `<span class="wikilink-missing">%s</span>`, escaped)
	} else {
		_, _ = w.WriteString(escaped)
	}
	return ast.WalkSkipChildren, nil
}

// renderEmbed renders ![[embed]]: the target's body when it is in scope,
// otherwise a placeholder that names nothing (specs/api.md §2.8). With an
// embed budget the first embed of a target renders it and later ones reuse
// that HTML; embeds over either limit show the placeholder (§3.2, R5-F14).
func (r *pageRenderer) renderEmbed(w util.BufWriter, target *uuid.UUID) {
	depth, _ := r.ctx.Value(depthKey{}).(int)
	if target != nil && r.opts.EmbedBody != nil && r.visible(*target) {
		ctx := context.WithValue(r.ctx, depthKey{}, depth+1)
		fetch := func() (string, bool) { return r.opts.EmbedBody(ctx, *target, depth+1) }
		body := ""
		ok := false
		if r.opts.Budget != nil {
			body, ok = r.opts.Budget.Render(*target, fetch)
		} else {
			body, ok = fetch()
		}
		if ok {
			_, _ = w.WriteString(body)
			return
		}
	}
	_, _ = w.WriteString(`<span class="embed-placeholder">Embedded content is not available.</span>`)
}

// visible reports subtree membership; without a hook nothing is visible.
func (r *pageRenderer) visible(pageID uuid.UUID) bool {
	return r.opts.Visible != nil && r.opts.Visible(r.ctx, pageID)
}

// renderThicketView shows a ```thicket-view fence as code (specs/markdown.md
// §3.5); collections are M5, so a view renders as the source it is.
func (r *pageRenderer) renderThicketView(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	view := n.(*markdown.ThicketView)
	_, _ = w.WriteString(`<pre><code class="language-thicket-view">`)
	_, _ = w.WriteString(stdhtml.EscapeString(strings.Join(view.Content, "\n")))
	_, _ = w.WriteString("</code></pre>\n")
	return ast.WalkSkipChildren, nil
}

// fenceLangRe keeps the info string to a single safe word for the class.
var fenceLangRe = regexp.MustCompile(`^[a-zA-Z0-9+._-]+$`)

// renderFencedCode highlights with Chroma when the language is known and
// emits class-based markup only (specs/markdown.md §5); anything else
// degrades to a plain escaped code block.
func (r *pageRenderer) renderFencedCode(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	block := n.(*ast.FencedCodeBlock)
	lang := ""
	if info := block.Language(source); len(info) > 0 {
		lang = strings.ToLower(string(info))
		if i := strings.IndexAny(lang, " \t"); i >= 0 {
			lang = lang[:i]
		}
	}
	code := string(block.Lines().Value(source))
	code = strings.TrimRight(code, "\n")
	lexer := lexers.Get(lang)
	if lexer != nil && fenceLangRe.MatchString(lang) {
		if r.highlight(w, lexer, code) {
			return ast.WalkSkipChildren, nil
		}
	}
	class := ""
	if fenceLangRe.MatchString(lang) {
		class = ` class="language-` + lang + `"`
	}
	_, _ = fmt.Fprintf(w, "<pre><code%s>%s</code></pre>\n", class, stdhtml.EscapeString(code))
	return ast.WalkSkipChildren, nil
}

// highlight writes the code block once per color scheme: a light and a dark
// <pre>, toggled by the prefers-color-scheme media query in the page CSS.
// Both use CSS classes, never inline styles (specs/markdown.md §5).
func (r *pageRenderer) highlight(w util.BufWriter, lexer chroma.Lexer, code string) bool {
	var buf bytes.Buffer
	ok := true
	for _, theme := range []struct{ prefix, style string }{
		{"light-", "github"},
		{"dark-", "github-dark"},
	} {
		it, err := lexer.Tokenise(nil, code)
		if err != nil {
			ok = false
			break
		}
		formatter := chromahtml.New(
			chromahtml.WithClasses(true),
			chromahtml.ClassPrefix(theme.prefix),
		)
		if err := formatter.Format(&buf, styles.Get(theme.style), it); err != nil {
			ok = false
			break
		}
	}
	if !ok {
		return false
	}
	_, _ = w.Write(buf.Bytes())
	_, _ = w.WriteString("\n")
	return true
}

// chromaCSSOnce memoizes the generated stylesheet.
var chromaCSSOnce sync.Once
var chromaCSSValue string

// ChromaCSS returns the stylesheet for the highlighted code blocks: both
// color schemes, each scoped to its <pre> class prefix, with the media
// queries that pick one.
func ChromaCSS() string {
	chromaCSSOnce.Do(func() {
		var buf bytes.Buffer
		for _, theme := range []struct{ prefix, style string }{
			{"light-", "github"},
			{"dark-", "github-dark"},
		} {
			formatter := chromahtml.New(
				chromahtml.WithClasses(true),
				chromahtml.ClassPrefix(theme.prefix),
			)
			if err := formatter.WriteCSS(&buf, styles.Get(theme.style)); err != nil {
				// Code blocks degrade to unstyled, but a broken
				// stylesheet must not vanish without a trace
				// (R5-F08).
				slog.Error("render: chroma stylesheet failed",
					"style", theme.style, "err", err)
				chromaCSSValue = ""
				return
			}
		}
		chromaCSSValue = buf.String() + `
@media (prefers-color-scheme: dark) {
	[class$="-chroma"]:not([class^="dark-"]) { display: none; }
}
@media (prefers-color-scheme: light) {
	[class^="dark-"] { display: none; }
}
`
	})
	return chromaCSSValue
}

// rawHTMLAllowed is the only raw HTML the dialect keeps (specs/markdown.md
// §1, §3.4): the toggle tags. Exact matches only, so nothing with an
// attribute or content of its own slips through; bluemonday is the second
// line of defense.
var rawHTMLAllowed = map[string]bool{
	"<details>":      true,
	"<details open>": true,
	"</details>":     true,
	"<summary>":      true,
	"</summary>":     true,
}

// summaryLineRe is the one-paragraph toggle opening: <summary>Title</summary>
// with plain text only. Bluemonday strips anything it does not know.
var summaryLineRe = regexp.MustCompile(`^<summary>[^<]*</summary>$`)

// rawHTMLLine reports whether a trimmed line of raw HTML may pass through.
func rawHTMLLine(line string) bool {
	return rawHTMLAllowed[line] || summaryLineRe.MatchString(line)
}

// renderHTMLBlock keeps <details>/<summary> lines and escapes every other
// raw HTML block as text (specs/markdown.md §1). A toggle written over a
// few lines parses as one block, so the rule applies per line.
func (r *pageRenderer) renderHTMLBlock(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	block := n.(*ast.HTMLBlock)
	lines := block.Lines()
	for i := range lines.Len() {
		seg := lines.At(i)
		text := strings.TrimSpace(string(seg.Value(source)))
		if rawHTMLLine(text) {
			_, _ = w.WriteString(text)
		} else {
			_, _ = w.WriteString(stdhtml.EscapeString(text))
		}
		_, _ = w.WriteString("\n")
	}
	return ast.WalkSkipChildren, nil
}

// renderRawHTML applies the same rule to inline raw HTML.
func (r *pageRenderer) renderRawHTML(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	raw := n.(*ast.RawHTML)
	text := strings.TrimSpace(string(raw.Segments.Value(source)))
	if rawHTMLAllowed[text] {
		_, _ = w.WriteString(text)
	} else {
		_, _ = w.WriteString(stdhtml.EscapeString(text))
	}
	return ast.WalkSkipChildren, nil
}

// fileLinkTransformer rewrites attachment URLs to the share path
// (specs/markdown.md §4, §5): /api/v1/files/… becomes
// <ShareBase>/files/…. The route itself enforces the scope at request time.
type fileLinkTransformer struct{ base string }

// Transform implements parser.ASTTransformer.
func (t *fileLinkTransformer) Transform(doc *ast.Document, _ gmtext.Reader, _ parser.Context) {
	if t.base == "" {
		return
	}
	const prefix = "/api/v1/files/"
	repl := t.base + "/files/"
	rewrite := func(dest []byte) []byte {
		if s := string(dest); strings.HasPrefix(s, prefix) {
			return []byte(repl + strings.TrimPrefix(s, prefix))
		}
		return dest
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Link:
			node.Destination = rewrite(node.Destination)
		case *ast.Image:
			node.Destination = rewrite(node.Destination)
		}
		return ast.WalkContinue, nil
	})
}
