package transfer

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/flungster/thicket/apps/api/internal/collection"
)

func TestSanitizeName(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"Normal title", "Normal title"},
		{`slash\colon*star?quote"lt"gt"pipe`, "slash-colon-star-quote-lt-gt-pipe"},
		{"tab\tand\x00control", "tab-and-control"},
		{"  trimmed  ", "trimmed"},
		{"", "Untitled"},
		{"   ", "Untitled"},
		// R7-F09: "." and ".." are path segments, not names.
		{".", "Untitled"},
		{"..", "Untitled"},
		{"///", "---"},
	}
	for _, c := range cases {
		if got := SanitizeName(c.in); got != c.want {
			t.Errorf("SanitizeName(%q) = %q, want %q", c.in, got, c.want)
		}
	}

	// The cap is 120 bytes and never splits a rune.
	long := strings.Repeat("a", 200)
	if got := SanitizeName(long); len(got) != 120 {
		t.Errorf("ASCII: len = %d, want 120", len(got))
	}
	wide := strings.Repeat("界", 41) // 123 bytes; 40 runes fit in 120
	if got := SanitizeName(wide); len(got) != 120 {
		t.Errorf("multi-byte: len = %d, want 120", len(got))
	}
}

func TestNameAllocator(t *testing.T) {
	t.Parallel()
	a := NewNameAllocator(false)
	for _, want := range []string{"Notes", "Notes (2)", "Notes (3)"} {
		if got := a.Allocate("Notes"); got != want {
			t.Errorf("Allocate = %q, want %q", got, want)
		}
	}
	// Folders and .md files of one page share the base, so the level's
	// allocator is the only guard; a distinct name passes through.
	if got := a.Allocate("Other"); got != "Other" {
		t.Errorf("Allocate = %q, want Other", got)
	}
}

func TestNameAllocatorSpaceLevelReserves(t *testing.T) {
	t.Parallel()
	a := NewNameAllocator(true)
	if got := a.Allocate("_space.yaml"); got != "_space.yaml (2)" {
		t.Errorf("reserved: got %q", got)
	}
	if got := a.Allocate("_attachments"); got != "_attachments (2)" {
		t.Errorf("reserved: got %q", got)
	}
	// Deeper levels do not reserve the layout names.
	b := NewNameAllocator(false)
	if got := b.Allocate("_attachments"); got != "_attachments" {
		t.Errorf("nested: got %q", got)
	}
}

func TestNameAllocatorSuffixFitsLimit(t *testing.T) {
	t.Parallel()
	a := NewNameAllocator(false)
	a.Allocate(strings.Repeat("x", 120))
	got := a.Allocate(strings.Repeat("x", 120))
	if len(got) != 120 {
		t.Errorf("len = %d, want 120 (%q)", len(got), got)
	}
	if !strings.HasSuffix(got, " (2)") {
		t.Errorf("got %q, want a (2) suffix", got)
	}
}

func basePage() PageFile {
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	updated := time.Date(2026, 12, 2, 11, 30, 0, 0, time.UTC)
	return PageFile{
		ID:        "019b0000-0000-7000-8000-000000000001",
		Title:     "Homelab Notes",
		CreatedAt: created,
		UpdatedAt: updated,
		Order:     3,
		FileName:  "Homelab Notes",
		ContentMd: "Body text.",
	}
}

func TestRenderPageFileNoFrontmatter(t *testing.T) {
	t.Parallel()
	out, err := RenderPageFile(basePage())
	if err != nil {
		t.Fatal(err)
	}
	want := "---\nthicket:\n" +
		"  id: 019b0000-0000-7000-8000-000000000001\n" +
		"  createdAt: \"2026-12-01T10:00:00Z\"\n" +
		"  updatedAt: \"2026-12-02T11:30:00Z\"\n" +
		"  order: 3\n" +
		"---\n" +
		"Body text."
	if out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestRenderPageFileKeepsUserFrontmatter(t *testing.T) {
	t.Parallel()
	p := basePage()
	p.FrontmatterRaw = "# a comment\ntags:\n  - homelab\n"
	out, err := RenderPageFile(p)
	if err != nil {
		t.Fatal(err)
	}
	// The user's text stays byte-identical above the thicket block.
	if !strings.HasPrefix(out, "---\n# a comment\ntags:\n  - homelab\nthicket:\n") {
		t.Errorf("user front-matter not kept byte-identical:\n%s", out)
	}
	if !strings.Contains(out, "  order: 3\n---\nBody text.") {
		t.Errorf("missing thicket tail or body:\n%s", out)
	}
}

func TestRenderPageFileTitleOnlyWhenNameDiffers(t *testing.T) {
	t.Parallel()
	p := basePage()
	out, err := RenderPageFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "title:") {
		t.Errorf("title written although the name is exact:\n%s", out)
	}

	p.FileName = "Homelab Notes (2)"
	out, err = RenderPageFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "  title: Homelab Notes\n") {
		t.Errorf("title missing after a clash rename:\n%s", out)
	}
}

func TestRenderPageFileIconAndCollection(t *testing.T) {
	t.Parallel()
	p := basePage()
	p.Icon = "🏠"
	schema := json.RawMessage(`{"properties":{"Due":{"type":"DATE"}}}`)
	p.Collection = &Collection{
		Schema: schema,
		Views: []collection.ExportedView{
			{ID: "019b0000-0000-7000-8000-00000000000a", Name: "All", Type: "TABLE", Definition: json.RawMessage(`{}`)},
		},
	}
	out, err := RenderPageFile(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		// yaml.v4 escapes astral-plane characters (emoji); the document
		// still parses back to the same icon.
		"  icon: \"\\U0001F3E0\"\n",
		"  collection:\n",
		"    schema:\n",
		"      properties:\n",
		"        Due:\n",
		"          type: \"DATE\"\n",
		"    views:\n",
		"      - id: \"019b0000-0000-7000-8000-00000000000a\"\n",
		"        name: \"All\"\n",
		"        type: \"TABLE\"\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestRewritePageLinks(t *testing.T) {
	t.Parallel()
	inExport := "019b0000-0000-7000-8000-000000000002"
	outside := "019b0000-0000-7000-8000-000000000003"
	resolve := func(id string) (string, bool) {
		if id == inExport {
			return "../Other space/Other Page.md", true
		}
		return "", false
	}
	body := "see [[Other Page|" + inExport + "]], [[Unresolved]], " +
		"[[target|alias]] and ![[Embedded|" + inExport + "]] and " +
		"[[Gone|" + outside + "]]"

	wiki := basePage()
	wiki.ContentMd = body
	wiki.LinkStyle = LinkStyleWiki
	out, err := RenderPageFile(wiki)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, body) {
		t.Errorf("WIKI changed the body:\n%s", out)
	}

	relative := basePage()
	relative.ContentMd = body
	relative.LinkStyle = LinkStyleRelative
	relative.ResolvePage = resolve
	out, err = RenderPageFile(relative)
	if err != nil {
		t.Fatal(err)
	}
	want := "see [Other Page](../Other%20space/Other%20Page.md), [[Unresolved]], " +
		"[[target|alias]] and ![[Embedded|" + inExport + "]] and " +
		"[[Gone|" + outside + "]]"
	if !strings.Contains(out, want) {
		t.Errorf("got:\n%s\nwant substring:\n%s", out, want)
	}
}

func TestRewriteAttachmentLinks(t *testing.T) {
	t.Parallel()
	fileID := "019b0000-0000-7000-8000-000000000004"
	resolve := func(id string) (string, bool) {
		if id == fileID {
			return "../../_attachments/" + fileID + "-photo.png", true
		}
		return "", false
	}
	p := basePage()
	p.ContentMd = "![alt](/api/v1/files/" + fileID + "/photo.png) and " +
		"[doc](/api/v1/files/019b0000-0000-7000-8000-00000000000f/report.pdf)"
	p.ResolveAttachment = resolve
	out, err := RenderPageFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "![alt](../../_attachments/"+fileID+"-photo.png)") {
		t.Errorf("image not rewritten:\n%s", out)
	}
	// An attachment outside the export keeps its instance URL.
	if !strings.Contains(out, "](/api/v1/files/019b0000-0000-7000-8000-00000000000f/report.pdf)") {
		t.Errorf("outside attachment rewritten:\n%s", out)
	}
}

func TestRenderSpaceYAML(t *testing.T) {
	t.Parallel()
	desc := "Everything homelab"
	icon := "🏠"
	out, err := RenderSpaceYAML("Homelab", &desc, &icon)
	if err != nil {
		t.Fatal(err)
	}
	// yaml.v4 escapes astral-plane characters and quotes a value containing
	// ": "; both parse back to the same text.
	if out != "name: Homelab\ndescription: Everything homelab\nicon: \"\\U0001F3E0\"\n" {
		t.Errorf("got:\n%s", out)
	}

	out, err = RenderSpaceYAML("Bare: colon", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out != "name: 'Bare: colon'\n" {
		t.Errorf("got:\n%s", out)
	}
}

func TestParseLinkStyle(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]LinkStyle{"": LinkStyleWiki, "WIKI": LinkStyleWiki, "wiki": LinkStyleWiki, "RELATIVE": LinkStyleRelative} {
		got, err := ParseLinkStyle(in)
		if err != nil || got != want {
			t.Errorf("ParseLinkStyle(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := ParseLinkStyle("DOCX"); err == nil {
		t.Error("ParseLinkStyle(DOCX) succeeded")
	}
}
