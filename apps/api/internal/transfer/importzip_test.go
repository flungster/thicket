package transfer

// The Thicket ZIP importer's pure half (MD§6, MD§7): the archive walk, the
// thicket: block split, the link rewrite and the partial-failure rules,
// without a database.

import (
	"archive/zip"
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/file"
)

// buildZip assembles an archive from name → content pairs.
func buildZip(t *testing.T, entries [][2]string) *zip.Reader {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

const testSpaceYAML = "name: Homelab\ndescription: Homelab notes\nicon: \"🏠\"\n"

// A well-formed export: the space metadata, the user front-matter kept
// byte-identical above the thicket: block, nesting by folder and the real
// title from thicket.title (MD§6).
func TestParseThicketZip(t *testing.T) {
	zr := buildZip(t, [][2]string{
		{"export/Homelab/_space.yaml", testSpaceYAML},
		{"export/Homelab/Getting Started.md", "---\ntags:\n  - guide\nthicket:\n  id: 11111111-1111-1111-1111-111111111111\n  icon: \"🚀\"\n  createdAt: \"2026-01-02T03:04:05Z\"\n  updatedAt: \"2026-02-03T04:05:06Z\"\n  order: 1\n---\nSee [[Second Page|22222222-2222-2222-2222-222222222222]].\n"},
		{"export/Homelab/Getting Started/Second Page.md", "---\nthicket:\n  id: 22222222-2222-2222-2222-222222222222\n  createdAt: \"2026-01-02T03:04:05Z\"\n  updatedAt: \"2026-01-02T03:04:05Z\"\n  order: 1\n---\nBack.\n"},
		{"export/Homelab/A-B.md", "---\nthicket:\n  id: 33333333-3333-3333-3333-333333333333\n  createdAt: \"2026-01-02T03:04:05Z\"\n  updatedAt: \"2026-01-02T03:04:05Z\"\n  order: 2\n  title: A/B\n---\nslash title\n"},
		{"export/_attachments/44444444-4444-4444-4444-444444444444-x.png", "not read here"},
	})

	spaces, report := parseThicketZip(zr)
	if len(report.Issues) != 0 {
		t.Fatalf("issues = %+v, want none", report.Issues)
	}
	if len(spaces) != 1 {
		t.Fatalf("spaces = %d, want 1", len(spaces))
	}
	sp := spaces[0]
	if sp.name != "Homelab" || sp.description != "Homelab notes" || sp.icon != "🏠" {
		t.Errorf("space = %+v", sp)
	}
	if len(sp.pages) != 2 {
		t.Fatalf("root pages = %d, want 2 (Getting Started, A-B)", len(sp.pages))
	}

	// thicket.order orders the siblings.
	root := sp.pages[0]
	if root.title != "Getting Started" {
		t.Errorf("first root title = %q", root.title)
	}
	if root.icon != "🚀" || root.fmRaw != "tags:\n  - guide\n" {
		t.Errorf("root icon/fm = %q / %q", root.icon, root.fmRaw)
	}
	created, _ := time.Parse(time.RFC3339, "2026-01-02T03:04:05Z")
	updated, _ := time.Parse(time.RFC3339, "2026-02-03T04:05:06Z")
	if !root.created.Equal(created) || !root.updated.Equal(updated) {
		t.Errorf("root timestamps = %s / %s", root.created, root.updated)
	}
	if root.oldID != "11111111-1111-1111-1111-111111111111" || root.newID == uuid.Nil {
		t.Errorf("root ids = %q / %s", root.oldID, root.newID)
	}

	// The folder nests the child under the same-named page.
	if len(root.children) != 1 || root.children[0].title != "Second Page" {
		t.Fatalf("children = %+v", root.children)
	}

	// thicket.title restores the real title, order 2 sorts after the root.
	second := sp.pages[1]
	if second.title != "A/B" || second.order != 2 {
		t.Errorf("second root = %q order %d", second.title, second.order)
	}
}

// A single top directory that is itself the space folder (a re-zipped export
// of one space) parses the same.
func TestParseThicketZipNoWrapper(t *testing.T) {
	zr := buildZip(t, [][2]string{
		{"Homelab/_space.yaml", testSpaceYAML},
		{"Homelab/A.md", "---\nthicket:\n  id: 11111111-1111-1111-1111-111111111111\n  createdAt: \"2026-01-02T03:04:05Z\"\n  updatedAt: \"2026-01-02T03:04:05Z\"\n  order: 1\n---\nx\n"},
	})
	spaces, report := parseThicketZip(zr)
	if len(spaces) != 1 || len(spaces[0].pages) != 1 {
		t.Fatalf("spaces = %+v issues = %+v", spaces, report.Issues)
	}
	if spaces[0].name != "Homelab" {
		t.Errorf("space name = %q", spaces[0].name)
	}
}

// A grouping folder without a same-named .md is transparent: its pages nest
// one level up.
func TestParseThicketZipGroupingFolder(t *testing.T) {
	zr := buildZip(t, [][2]string{
		{"export/S/_space.yaml", "name: S\n"},
		{"export/S/Group/B.md", "---\nthicket:\n  id: 11111111-1111-1111-1111-111111111111\n  createdAt: \"2026-01-02T03:04:05Z\"\n  updatedAt: \"2026-01-02T03:04:05Z\"\n  order: 1\n---\nx\n"},
	})
	spaces, _ := parseThicketZip(zr)
	if len(spaces) != 1 || len(spaces[0].pages) != 1 || spaces[0].pages[0].title != "B" {
		t.Fatalf("spaces = %+v", spaces)
	}
}

// Invalid front-matter imports the page with the file kept as text in its
// body and lists it in the report (MD§7.1).
func TestParseThicketZipInvalidFrontMatter(t *testing.T) {
	bad := "---\nthicket:\n  id: not-a-uuid\n---\nbody text\n"
	zr := buildZip(t, [][2]string{
		{"export/S/_space.yaml", "name: S\n"},
		{"export/S/Bad.md", bad},
		{"export/S/Good.md", "---\nthicket:\n  id: 11111111-1111-1111-1111-111111111111\n  createdAt: \"2026-01-02T03:04:05Z\"\n  updatedAt: \"2026-01-02T03:04:05Z\"\n  order: 1\n---\nok\n"},
	})
	spaces, report := parseThicketZip(zr)
	if len(report.Issues) != 1 || report.Issues[0].File != "export/S/Bad.md" {
		t.Fatalf("issues = %+v", report.Issues)
	}
	if len(spaces) != 1 || len(spaces[0].pages) != 2 {
		t.Fatalf("spaces = %+v", spaces)
	}
	var badPage *pageTree
	for _, pg := range spaces[0].pages {
		if pg.title == "Bad" {
			badPage = pg
		}
	}
	if badPage == nil {
		t.Fatal("the bad page did not import")
	}
	if badPage.body != bad || badPage.oldID != "" || badPage.fmRaw != "" {
		t.Errorf("bad page = body %q oldID %q fm %q", badPage.body, badPage.oldID, badPage.fmRaw)
	}
}

// An archive with no space folders yields none.
func TestParseThicketZipNoSpaces(t *testing.T) {
	zr := buildZip(t, [][2]string{
		{"loose.txt", "x"},
	})
	spaces, _ := parseThicketZip(zr)
	if len(spaces) != 0 {
		t.Fatalf("spaces = %+v", spaces)
	}
}

func TestSplitThicketBlock(t *testing.T) {
	fm := "tags:\n  - guide\nthicket:\n  id: x\n  order: 1\n"
	block, userFM, ok := splitThicketBlock(fm)
	if !ok || block != "thicket:\n  id: x\n  order: 1\n" || userFM != "tags:\n  - guide\n" {
		t.Errorf("split = %q %q %v", block, userFM, ok)
	}
	if _, _, ok := splitThicketBlock("tags: []\n"); ok {
		t.Error("front-matter without a thicket block split")
	}
	if _, _, ok := splitThicketBlock(""); ok {
		t.Error("empty front-matter split")
	}
}

func TestRewriteImportLinks(t *testing.T) {
	newID := uuid.MustParse("99999999-9999-9999-9999-999999999999")
	ids := map[string]uuid.UUID{"11111111-1111-1111-1111-111111111111": newID}
	body := "See [[A|11111111-1111-1111-1111-111111111111]], ![[B|11111111-1111-1111-1111-111111111111]], [[Nobody]], [[alias|text]] and [[C|88888888-8888-8888-8888-888888888888]]."
	got := rewriteImportLinks(body, ids)
	want := "See [[A|" + newID.String() + "]], ![[B|" + newID.String() + "]], [[Nobody]], [[alias|text]] and [[C|88888888-8888-8888-8888-888888888888]]."
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if rewriteImportLinks(body, nil) != body {
		t.Error("nil map rewrote links")
	}
	if !strings.Contains(got, "[[C|88888888") {
		t.Error("an unmapped id was rewritten")
	}
}

// sortedPages orders siblings by thicket.order, then title, then path, and
// leaves the input alone.
func TestSortedPages(t *testing.T) {
	pages := []*pageTree{
		{title: "Beta", order: 2, file: "late.md"},
		{title: "Alpha", order: 1, file: "zeta.md"},
		{title: "Alpha", order: 1, file: "alpha.md"},
		{title: "Beta", order: 1, file: "beta.md"},
	}
	got := sortedPages(pages)
	var order []string
	for _, pg := range got {
		order = append(order, pg.file)
	}
	want := []string{"alpha.md", "zeta.md", "beta.md", "late.md"}
	if !slices.Equal(order, want) {
		t.Fatalf("sorted = %v, want %v", order, want)
	}
	if pages[0].title != "Beta" || pages[0].file != "late.md" {
		t.Error("sortedPages mutated its input")
	}
}

// The attachment planner (MD§6, MD§7.1): accepted entries get pre-assigned
// ids and their relative links are rewritten to instance URLs; oversized,
// denied-type and unreferenced entries are skipped and listed; links the
// archive does not carry stay as they are.
func TestPlanImportAttachments(t *testing.T) {
	const pngID = "11111111-1111-1111-1111-111111111111"
	const htmlID = "22222222-2222-2222-2222-222222222222"
	const bigID = "33333333-3333-3333-3333-333333333333"
	const missingID = "44444444-4444-4444-4444-444444444444"
	png := []byte("\x89PNG\r\n\x1a\nrest of the picture")
	zr := buildZip(t, [][2]string{
		{"export/S/_space.yaml", "name: S\n"},
		{"export/S/P.md", "![diagram](../_attachments/" + pngID + "-diagram.png)\n" +
			"![chart](../_attachments/" + pngID + "-chart%231.png)\n" +
			"<a href=\"x\"></a>\n![page](../_attachments/" + htmlID + "-page.html)\n" +
			"![huge](../_attachments/" + bigID + "-huge.png)\n" +
			"![gone](../_attachments/" + missingID + "-gone.png)\n"},
		{"export/_attachments/" + pngID + "-diagram.png", string(png)},
		{"export/_attachments/" + pngID + "-chart#1.png", string(png)},
		{"export/_attachments/" + htmlID + "-page.html", "<html><body>no</body></html>"},
		{"export/_attachments/" + bigID + "-huge.png", strings.Repeat("x", 100)},
		{"export/_attachments/" + pngID + "-orphan.png", string(png)},
	})
	spaces, _ := parseThicketZip(zr)

	s := &Service{files: file.New(nil, nil, 64)}
	tasks, issues := s.planImportAttachments(zr, spaces)

	byFilename := map[string]*attachmentTask{}
	for _, task := range tasks {
		byFilename[task.filename] = task
	}
	if len(tasks) != 2 || byFilename["diagram.png"] == nil || byFilename["chart#1.png"] == nil {
		t.Fatalf("tasks = %+v", tasks)
	}
	if tasks[0].pageID != spaces[0].pages[0].newID || tasks[0].id == uuid.Nil {
		t.Errorf("task = %+v", tasks[0])
	}

	reasons := map[string]string{}
	for _, issue := range issues {
		reasons[issue.Reason] = issue.File
	}
	if reasons["oversized, skipped"] != bigID+"-huge.png" {
		t.Errorf("issues = %+v", issues)
	}
	if reasons["denied file type, skipped"] != htmlID+"-page.html" {
		t.Errorf("issues = %+v", issues)
	}
	if len(issues) != 2 {
		t.Errorf("issues = %+v, want only the two skips", issues)
	}

	body := spaces[0].pages[0].body
	if !strings.Contains(body, "](/api/v1/files/"+tasks[0].id.String()+"/diagram.png)") {
		t.Errorf("diagram link not rewritten: %s", body)
	}
	if strings.Contains(body, "chart%231.png") || !strings.Contains(body, "/chart#1.png)") {
		t.Errorf("encoded filename not rewritten: %s", body)
	}
	if !strings.Contains(body, "../_attachments/"+htmlID) || !strings.Contains(body, "../_attachments/"+bigID) || !strings.Contains(body, "../_attachments/"+missingID) {
		t.Errorf("skipped or unknown links changed: %s", body)
	}
}

// The view-block remap (MD§7): collection and view ids in a thicket-view
// fence map onto the imported ids; ids the archive does not carry stay.
func TestRewriteImportViewBlocks(t *testing.T) {
	const (
		oldColl = "11111111-1111-1111-1111-111111111111"
		newColl = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		oldView = "22222222-2222-2222-2222-222222222222"
		newView = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
		keep    = "33333333-3333-3333-3333-333333333333"
	)
	body := "```thicket-view\ncollection: " + oldColl + "\nview: " + oldView + "\n```\n" +
		"```thicket-view\ncollection: " + keep + "\nview: " + keep + "\n```\n"

	got := rewriteImportViewBlocks(body,
		map[string]uuid.UUID{oldColl: uuid.MustParse(newColl)},
		map[string]uuid.UUID{oldView: uuid.MustParse(newView)})

	if !strings.Contains(got, "collection: "+newColl) || !strings.Contains(got, "view: "+newView) {
		t.Errorf("known ids not remapped: %s", got)
	}
	if strings.Contains(got, oldColl) || strings.Contains(got, oldView) {
		t.Errorf("old ids survived: %s", got)
	}
	if n := strings.Count(got, keep); n != 2 {
		t.Errorf("unknown ids changed: %s", got)
	}
}
