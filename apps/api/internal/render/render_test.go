package render_test

// The render pipeline (specs/markdown.md §5, specs/api.md §2.8): goldmark
// GFM + the Thicket extension, Thicket syntax resolved against the published
// subtree, Chroma class-based highlighting, then one bluemonday pass that
// must leave every XSS vector inert. These are the "done when" cases of
// M4-T04: script tags, javascript: links, event-handler attributes and SVG
// all render as text or get stripped.

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/render"
)

func html(t *testing.T, body string, opts render.Options) string {
	t.Helper()
	out, err := render.HTML(context.Background(), body, opts)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	return string(out)
}

// containsAny reports whether s holds any of the fragments.
func containsAny(s string, fragments ...string) bool {
	for _, f := range fragments {
		if strings.Contains(s, f) {
			return true
		}
	}
	return false
}

func TestBasicMarkdown(t *testing.T) {
	out := html(t, "# Title\n\nSome **bold** and *emphasis*.\n", render.Options{})
	for _, want := range []string{"<h1>Title</h1>", "<strong>bold</strong>", "<em>emphasis</em>"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestGFM(t *testing.T) {
	body := "| a | b |\n|---|---|\n| 1 | 2 |\n\n- [x] done\n- [ ] todo\n\n~~gone~~\n\nhttps://example.com\n"
	out := html(t, body, render.Options{})
	for _, want := range []string{"<table>", "<th>a</th>", "<del>gone</del>"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	// Task lists render disabled checkboxes (markdown.md §5 allows them).
	if !strings.Contains(out, `type="checkbox"`) || !strings.Contains(out, "disabled") {
		t.Errorf("task list checkbox missing:\n%s", out)
	}
	if !strings.Contains(out, `href="https://example.com"`) {
		t.Errorf("autolink missing:\n%s", out)
	}
}

func TestXSSIsInert(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		forbidden []string
		required  []string
	}{
		{
			name:      "script tag",
			body:      `<script>alert(1)</script>`,
			forbidden: []string{"<script", "alert(1)</script>"},
			required:  []string{"&lt;script&gt;"},
		},
		{
			name:      "event handler attribute",
			body:      `<img src=x onerror=alert(1)>`,
			forbidden: []string{"<img", "<svg"},
			required:  []string{"&lt;img"},
		},
		{
			name:      "svg with onload",
			body:      `<svg onload="alert(1)"><circle></circle></svg>`,
			forbidden: []string{"<svg", "<circle"},
			required:  []string{"&lt;svg"},
		},
		{
			name:      "iframe",
			body:      `<iframe src="https://evil.example"></iframe>`,
			forbidden: []string{"<iframe"},
			required:  []string{"&lt;iframe"},
		},
		{
			name:      "javascript link",
			body:      `[click](javascript:alert(1))`,
			forbidden: []string{"javascript:"},
			required:  []string{"click"},
		},
		{
			name:      "javascript link case and space tricks",
			body:      `[click](JaVaScRiPt:alert(1)) [two](java\tscript:alert(1))`,
			forbidden: []string{"javascript:", "JaVaScRiPt:", "script:alert"},
		},
		{
			name:      "data uri image",
			body:      `![x](data:text/html,<script>alert(1)</script>)`,
			forbidden: []string{"data:text/html"},
		},
		{
			name:      "style element",
			body:      `<style>body{display:none}</style>`,
			forbidden: []string{"<style"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := html(t, tc.body, render.Options{})
			if containsAny(out, tc.forbidden...) {
				t.Errorf("forbidden fragment in output:\n%s", out)
			}
			for _, want := range tc.required {
				if !strings.Contains(out, want) {
					t.Errorf("output missing %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestDetailsAndSummarySurvive(t *testing.T) {
	body := "<details>\n<summary>Click me</summary>\n\nBody **here**.\n\n</details>\n\nAfter.\n"
	out := html(t, body, render.Options{})
	for _, want := range []string{"<details>", "<summary>Click me</summary>", "<strong>here</strong>", "After."} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	// Other raw HTML is escaped text (markdown.md §1), not omitted silently.
	esc := html(t, "<marquee>hi</marquee>", render.Options{})
	if !strings.Contains(esc, "&lt;marquee&gt;") {
		t.Errorf("raw HTML not escaped:\n%s", esc)
	}
}

func TestCallouts(t *testing.T) {
	out := html(t, "> [!NOTE]\n> Body text\n", render.Options{})
	for _, want := range []string{
		`class="thicket-callout"`, `data-callout="NOTE"`,
		"thicket-callout-marker", "thicket-callout-type", ">NOTE</span>",
		"thicket-callout-body", "Body text",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "<blockquote>") {
		t.Errorf("callout still a blockquote:\n%s", out)
	}

	title := html(t, "> [!TIP] Shortcut\n> Do the thing\n", render.Options{})
	if !strings.Contains(title, `data-callout="TIP"`) || !strings.Contains(title, "Shortcut") {
		t.Errorf("titled callout wrong:\n%s", title)
	}

	unknown := html(t, "> [!MYSTERY]\n> ???\n", render.Options{})
	if !strings.Contains(unknown, `data-callout="NOTE"`) {
		t.Errorf("unknown type must render as NOTE:\n%s", unknown)
	}

	// An ordinary blockquote is untouched.
	plain := html(t, "> just a quote\n", render.Options{})
	if !strings.Contains(plain, "<blockquote>") || strings.Contains(plain, "thicket-callout") {
		t.Errorf("plain blockquote changed:\n%s", plain)
	}
}

func TestWikiLinks(t *testing.T) {
	id := uuid.New()
	other := uuid.New()
	visible := map[uuid.UUID]bool{id: true}
	opts := render.Options{
		ShareBase: "/share/tok",
		Visible:   func(_ context.Context, u uuid.UUID) bool { return visible[u] },
	}

	resolved := html(t, "[[Doc|"+id.String()+"]]", opts)
	for _, want := range []string{
		`<a class="wikilink" href="/share/tok/p/` + id.String() + `"`,
		">Doc</a>",
	} {
		if !strings.Contains(resolved, want) {
			t.Errorf("resolved link missing %q:\n%s", want, resolved)
		}
	}

	outside := html(t, "[[Secret|"+other.String()+"]]", opts)
	if strings.Contains(outside, "href") || strings.Contains(outside, other.String()) {
		t.Errorf("out-of-subtree link leaks href or id:\n%s", outside)
	}
	if !strings.Contains(outside, "Secret") {
		t.Errorf("out-of-subtree link lost its text:\n%s", outside)
	}

	missing := html(t, "[[Nope]]", opts)
	if !strings.Contains(missing, `<span class="wikilink-missing">Nope</span>`) {
		t.Errorf("unresolved link wrong:\n%s", missing)
	}

	// The escaped separator of the resolved form inside tables (markdown.md
	// §3.1: the "[[Old\|uuid]]" spelling) still resolves and shows the title.
	escaped := html(t, `[[Old\|`+id.String()+"]]"+`"`, opts)
	for _, want := range []string{
		`<a class="wikilink" href="/share/tok/p/` + id.String() + `"`,
		">Old</a>",
	} {
		if !strings.Contains(escaped, want) {
			t.Errorf("escaped-separator link missing %q:\n%s", want, escaped)
		}
	}
}

func TestWikiLinkTitleResolution(t *testing.T) {
	id := uuid.New()
	opts := render.Options{
		ShareBase: "/share/tok",
		Visible:   func(context.Context, uuid.UUID) bool { return true },
		ResolveTitle: func(_ context.Context, title string) (uuid.UUID, bool) {
			if strings.EqualFold(title, "Child page") {
				return id, true
			}
			return uuid.Nil, false
		},
	}
	out := html(t, "[[child page]]", opts)
	if !strings.Contains(out, `<a class="wikilink" href="/share/tok/p/`+id.String()+`"`) ||
		!strings.Contains(out, ">child page</a>") {
		t.Errorf("title resolution wrong:\n%s", out)
	}
}

// Zero Options means no scope information: every hook nil. The documented
// contract (render.Options) is a conservative render — no hrefs, no ids,
// no embedded bodies (R5-F05).
func TestNoHooksRenderConservatively(t *testing.T) {
	id := uuid.New()
	opts := render.Options{}

	withID := html(t, "[[Doc|"+id.String()+"]]", opts)
	if strings.Contains(withID, "href") || strings.Contains(withID, id.String()) {
		t.Errorf("id-targeted link leaks href or id without hooks:\n%s", withID)
	}
	if !strings.Contains(withID, "Doc") {
		t.Errorf("id-targeted link lost its text:\n%s", withID)
	}

	byTitle := html(t, "[[Child page]]", opts)
	if !strings.Contains(byTitle, `<span class="wikilink-missing">Child page</span>`) {
		t.Errorf("title link without ResolveTitle should render missing:\n%s", byTitle)
	}

	embed := html(t, "![[Doc|"+id.String()+"]]", opts)
	if !strings.Contains(embed, `<span class="embed-placeholder">Embedded content is not available.</span>`) {
		t.Errorf("embed without EmbedBody should render the placeholder:\n%s", embed)
	}
}

func TestEmbeds(t *testing.T) {
	id := uuid.New()
	other := uuid.New()
	embedBody := func(_ context.Context, u uuid.UUID, _ int) (string, bool) {
		if u == id {
			return "<p>Embedded content</p>", true
		}
		return "", false
	}
	opts := render.Options{
		ShareBase: "/share/tok",
		Visible:   func(_ context.Context, u uuid.UUID) bool { return u == id },
		EmbedBody: embedBody,
	}

	in := html(t, "![[Doc|"+id.String()+"]]", opts)
	if !strings.Contains(in, "Embedded content") {
		t.Errorf("embed body missing:\n%s", in)
	}
	if strings.Contains(in, "Doc") {
		t.Errorf("embed leaked the target title:\n%s", in)
	}

	out := html(t, "![[Secret|"+other.String()+"]]", opts)
	if strings.Contains(out, "Secret") || strings.Contains(out, other.String()) {
		t.Errorf("out-of-subtree embed leaks:\n%s", out)
	}
	if !strings.Contains(out, "embed-placeholder") {
		t.Errorf("out-of-subtree embed has no placeholder:\n%s", out)
	}

	missing := html(t, "![[Nowhere]]", opts)
	if !strings.Contains(missing, "embed-placeholder") || strings.Contains(missing, "Nowhere") {
		t.Errorf("unresolved embed wrong:\n%s", missing)
	}
}

func TestEmbedsStopAtOneLevel(t *testing.T) {
	mid := uuid.New()
	inner := uuid.New()
	var opts render.Options
	opts.ShareBase = "/share/tok"
	opts.Visible = func(context.Context, uuid.UUID) bool { return true }
	// The embed callback renders the target body with the same options, the
	// way the share handlers do; the depth guard must stop the recursion.
	opts.EmbedBody = func(ctx context.Context, u uuid.UUID, _ int) (string, bool) {
		if u != mid {
			return "", false
		}
		out, err := render.HTML(ctx, "![[Inner|"+inner.String()+"]]", opts)
		if err != nil {
			t.Fatalf("nested render: %v", err)
		}
		return "<div>" + string(out) + "</div>", true
	}
	out := html(t, "![[Mid|"+mid.String()+"]]", opts)
	if !strings.Contains(out, "embed-placeholder") {
		t.Errorf("nested embed did not stop at one level:\n%s", out)
	}
}

func TestFileLinksRewritten(t *testing.T) {
	opts := render.Options{ShareBase: "/share/tok"}
	out := html(t, "![pic](/api/v1/files/abc/pic.png) and [doc](/api/v1/files/def/doc.pdf)", opts)
	if !strings.Contains(out, `src="/share/tok/files/abc/pic.png"`) {
		t.Errorf("image not rewritten:\n%s", out)
	}
	if !strings.Contains(out, `href="/share/tok/files/def/doc.pdf"`) {
		t.Errorf("file link not rewritten:\n%s", out)
	}
	if strings.Contains(out, "/api/v1/files/") {
		t.Errorf("api file url survived:\n%s", out)
	}

	// Without a share base nothing is rewritten.
	plain := html(t, "[doc](/api/v1/files/def/doc.pdf)", render.Options{})
	if !strings.Contains(plain, `href="/api/v1/files/def/doc.pdf"`) {
		t.Errorf("link changed without ShareBase:\n%s", plain)
	}
}

func TestRelativeLinksSurvive(t *testing.T) {
	out := html(t, "[jump](#section) [root](/elsewhere)", render.Options{})
	if !strings.Contains(out, `href="#section"`) {
		t.Errorf("anchor link stripped:\n%s", out)
	}
	if !strings.Contains(out, `href="/elsewhere"`) {
		t.Errorf("relative link stripped:\n%s", out)
	}
}

func TestThicketViewRendersUnavailablePlaceholder(t *testing.T) {
	body := "```thicket-view\ncollection: 0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e\nview: 0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d5f\n```\n"
	out := html(t, body, render.Options{})
	if !strings.Contains(out, "Embedded content is not available.") {
		t.Errorf("thicket-view has no placeholder:\n%s", out)
	}
	// The fence and its ids must not reach the page at all (COL§10).
	if strings.Contains(out, "thicket-view") || strings.Contains(out, "collection:") {
		t.Errorf("thicket-view source leaked:\n%s", out)
	}
}

func TestCodeHighlightingUsesClasses(t *testing.T) {
	body := "```go\nfunc main() {\n\tprintln(\"hi\")\n}\n```\n"
	out := html(t, body, render.Options{})
	if !strings.Contains(out, "chroma") {
		t.Errorf("no chroma highlighting:\n%s", out)
	}
	if strings.Contains(out, "style=") {
		t.Errorf("chroma emitted inline styles:\n%s", out)
	}
	if !strings.Contains(out, `<span class=`) {
		t.Errorf("no class-based tokens:\n%s", out)
	}

	// An unknown language degrades to a plain escaped code block.
	plain := html(t, "```no-such-lang-xyz\n<b>raw</b>\n```", render.Options{})
	if !strings.Contains(plain, "&lt;b&gt;raw&lt;/b&gt;") {
		t.Errorf("unknown fence not escaped:\n%s", plain)
	}
}

func TestChromaCSSCoversBothModes(t *testing.T) {
	css := render.ChromaCSS()
	if !strings.Contains(css, ".light") || !strings.Contains(css, ".dark") {
		t.Errorf("CSS lacks light/dark scopes:\n%s", css)
	}
}

// Repeated embeds must not re-render their target, and a page's embedded
// output must stay bounded (R5-F14; markdown.md §3.2, per the Q-028
// answer): each target renders once per request and later embeds of a
// rendered target reuse that HTML.

func TestEmbedBudgetLimits(t *testing.T) {
	id := uuid.New()

	calls := 0

	opts := render.Options{ShareBase: "/share/tok"}
	opts.Budget = render.NewEmbedBudget()

	opts.Visible = func(context.Context, uuid.UUID) bool { return true }
	opts.EmbedBody = func(_ context.Context, u uuid.UUID, _ int) (string, bool) {
		if u != id { // unresolved embeds show the placeholder (§2.8)
			return "", false

		}

		calls++ // the hook must run once per target, not once per embed
		return "<p>Embedded content</p>", true

	}

	in := html(t, "![[A|"+id.String()+"]] and ![[B|"+id.String()+"]]", opts)
	if calls != 1 {
		t.Errorf("fetch hook called %d times, want once per target", calls)

	}

	if got := strings.Count(in, "Embedded content"); got != 2 {
		t.Errorf("cached embed written %d times, want both to show it", got)

	}

	big := uuid.New()
	huge := strings.Repeat("x", 3<<20) // one embed fits in the budget, two do not
	opts.EmbedBody = func(_ context.Context, u uuid.UUID, _ int) (string, bool) {
		if u != big {
			return "", false

		}

		return huge, true

	}

	capped := html(t, "![[A|"+big.String()+"]] and ![[B|"+big.String()+"]]", opts)
	if got := strings.Count(capped, `<span class="embed-placeholder">`); got != 1 {
		t.Errorf("oversized repeat shows %d placeholders, want the second embed only", got)

	}

	unresolvable := html(t, "![[A|"+uuid.New().String()+"]] and ![[B|"+uuid.New().String()+"]]", opts)
	if got := strings.Count(unresolvable, `<span class="embed-placeholder">`); got != 2 {
		t.Errorf("unresolvable embeds show %d placeholders, want two", got)

	}

	if _, ok := render.NewEmbedBudget().Render(id, func() (string, bool) { return "", true }); !ok {
		t.Error("a fresh budget must not be spent")

	}

	opts.Budget = render.NewEmbedBudget() // fresh budget for the count test
	opts.EmbedBody = func(context.Context, uuid.UUID, int) (string, bool) {
		return "<p>x</p>", true

	}

	doc := ""       // a page with 105 embeds of distinct targets
	for range 105 { // first 100 expand, the rest show placeholders
		doc += "![[P|" + uuid.New().String() + "]]\n"

	}

	expansion := strings.Count(html(t, doc, opts), `<span class="embed-placeholder">`)
	if expansion != 5 { // only the last five fit within MaxEmbedsPerPage
		t.Errorf("over-limit embeds show %d placeholders, want five", expansion)

	}
}
