package transfer

// The Thicket ZIP importer's pure half (MD§6, MD§7): the archive walk, the
// thicket: block split, the link rewrite and the partial-failure rules,
// without a database.

import (
	"archive/zip"
	"bytes"
	"maps"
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

// oversizedIssues returns the files listed as oversized.
func oversizedIssues(report ImportReport) []string {
	var files []string
	for _, issue := range report.Issues {
		if issue.Reason == "oversized, skipped" {
			files = append(files, issue.File)
		}
	}
	return files
}

// R7-F28: both importers skip a page file over 10 MiB and list it; one of
// exactly 10 MiB and the skipped file's children still import.
func TestImportSkipsOversizedPageFiles(t *testing.T) {
	limit := strings.Repeat("a", 10<<20)
	zr := buildZip(t, [][2]string{
		{"Space/_space.yaml", testSpaceYAML},
		{"Space/Big.md", limit + "a"},
		{"Space/Big/Child.md", "child"},
		{"Space/Limit.md", limit},
	})
	want := []string{"Space/Big.md"}

	titles := func(pages []*pageTree) map[string]int {
		out := map[string]int{}
		forEachPageTree(pages, func(pg *pageTree) { out[pg.title] = len(pg.body) })
		return out
	}

	spaces, report := parseThicketZip(zr)
	if got := oversizedIssues(report); !slices.Equal(got, want) {
		t.Errorf("Thicket: oversized = %q, want %q", got, want)
	}
	if len(spaces) != 1 {
		t.Fatalf("Thicket: spaces = %d, want 1", len(spaces))
	}
	if got := titles(spaces[0].pages); !maps.Equal(got, map[string]int{"Child": 5, "Limit": 10 << 20}) {
		t.Errorf("Thicket: pages and body sizes = %v", got)
	}

	parsed, err := parseMdZip(zr)
	if err != nil {
		t.Fatal(err)
	}
	if got := oversizedIssues(parsed.report); !slices.Equal(got, want) {
		t.Errorf("Markdown: oversized = %q, want %q", got, want)
	}
	// The folder Big/ still makes an empty page for its child.
	if got := titles(parsed.trees); !maps.Equal(got, map[string]int{"Space": 0, "Big": 0, "Child": 5, "Limit": 10 << 20}) {
		t.Errorf("Markdown: pages and body sizes = %v", got)
	}

	// A vault whose only page is too large is still a Markdown import.
	parsed, err = parseMdZip(buildZip(t, [][2]string{{"Big.md", limit + "a"}}))
	if err != nil || !slices.Equal(oversizedIssues(parsed.report), []string{"Big.md"}) {
		t.Errorf("only an oversized page: issues %+v, err %v", parsed.report.Issues, err)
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
	got, counts := rewriteImportLinks(body, ids)
	want := "See [[A|" + newID.String() + "]], ![[B|" + newID.String() + "]], [[Nobody]], [[alias|text]] and [[C|88888888-8888-8888-8888-888888888888]]."
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if out, _ := rewriteImportLinks(body, nil); out != body {
		t.Error("nil map rewrote links")
	}
	if !strings.Contains(got, "[[C|88888888") {
		t.Error("an unmapped id was rewritten")
	}
	// R7-F15: the mapped link and embed count resolved; every other page
	// link counts unresolved.
	if counts.resolved != 2 || counts.unresolved != 3 { // A, !B / Nobody, alias|text, C
		t.Errorf("counts = %+v, want 2 resolved / 3 unresolved", counts)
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

// R7-F06: long titles are cut and NUL bytes / invalid UTF-8 removed, without
// touching clean pages.
func TestCleanPageFields(t *testing.T) {
	long := strings.Repeat("T", 600)
	pg := &pageTree{title: long, icon: "😀\x00", fmRaw: "tag: ok\n", body: "a\x00b\xff"}
	if !cleanPageFields(pg) {
		t.Fatal("dirty page not marked changed")
	}
	if len([]rune(pg.title)) != importMaxTitle || !strings.HasPrefix(pg.title, "TTT") {
		t.Errorf("title not cut to %d runes: len=%d", importMaxTitle, len([]rune(pg.title)))
	}
	if pg.icon != "" || pg.body != "ab" { // R7-F33: a bad icon is dropped, not repaired
		t.Errorf("icon not dropped or NUL / invalid UTF-8 not stripped: icon=%q body=%q", pg.icon, pg.body)
	}

	clean := &pageTree{title: "Fine", icon: "", fmRaw: "", body: "clean"}
	if cleanPageFields(clean) {
		t.Error("clean page reported changed")
	}

	nulTitle := &pageTree{title: "Bad\x00Title"}
	if !cleanPageFields(nulTitle) || nulTitle.title != "BadTitle" {
		t.Errorf("NUL in title not removed: %q", nulTitle.title)
	}
}

// R7-F06: the user's front-matter must survive both YAML parsing and JSON
// marshalling, exactly what marshalProperties in page/service.go does.
func TestValidUserFrontmatter(t *testing.T) {
	if !validUserFrontmatter("") || !validUserFrontmatter("tag: alpha\n") {
		t.Error("empty or valid front-matter rejected")
	}
	if validUserFrontmatter("not a mapping at all\n") {
		t.Error("non-mapping front-matter accepted")
	}
	if validUserFrontmatter("value: .nan\n") { // parses, but NaN breaks json.Marshal
		t.Error("NaN value survived the JSON check")
	}
	// YAML escapes put a NUL into the parsed value, which Postgres refuses in
	// jsonb although the raw text holds none.
	for _, fm := range []string{
		"k: \"a\\0b\"\n",
		"k: \"a\\x00b\"\n",
		"k: \"a\\u0000b\"\n",
		"\"k\\0\": v\n",
		"list: [ok, \"a\\0b\"]\n",
		"outer: {inner: [{deep: \"a\\0b\"}]}\n",
	} {
		if validUserFrontmatter(fm) {
			t.Errorf("escaped NUL accepted: %q", fm)
		}
	}
	// The escape written out as text holds no NUL and stays valid.
	if !validUserFrontmatter("k: 'a\\0b and a\\u0000b'\n") {
		t.Error("literal backslash text rejected")
	}
}

// R7-F06: parseThicketPageFile keeps an unreadable user front-matter as body
// text and lists the file, instead of letting it abort the write later.
func TestParseThicketPageFileInvalidUserFrontmatter(t *testing.T) {
	pageID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	file := "Space/Broken.md"
	data := strings.Join([]string{
		"---",
		"a scalar, not a mapping",
		"thicket:",
		"  id: " + pageID.String(),
		`  createdAt: "2026-12-01T10:00:00Z"`,
		`  updatedAt: "2026-12-01T11:30:00Z"`,
		"  order: 1",
		"---", "", "The body.", ""}, "\n")

	pg, issue := parseThicketPageFile(file, []byte(data))
	if pg == nil || issue == nil {
		t.Fatalf("expected page and issue, got pg=%v issue=%v", pg, issue)
	}
	if !strings.Contains(issue.Reason, "invalid front-matter") {
		t.Errorf("issue reason = %q", issue.Reason)
	}
	if pg.fmRaw != "" {
		t.Errorf("fmRaw must be empty for a kept-as-text page: %q", pg.fmRaw)
	}
	if !strings.Contains(pg.body, "The body.") || !strings.HasPrefix(pg.body, "---") {
		t.Errorf("whole file not kept as text: %q", pg.body)
	}

	valid := strings.Join([]string{
		"---",
		"tag: alpha",
		"thicket:",
		"  id: " + pageID.String(),
		`  createdAt: "2026-12-01T10:00:00Z"`,
		`  updatedAt: "2026-12-01T11:30:00Z"`,
		"  order: 2",
		"---", "", "Clean body.", ""}, "\n")
	ok, issue := parseThicketPageFile("Space/Good.md", []byte(valid))
	if ok == nil || issue != nil {
		t.Fatalf("valid page failed: pg=%v issue=%v", ok, issue)
	}
	if ok.fmRaw != "tag: alpha\n" || !strings.Contains(ok.body, "Clean body.") {
		t.Errorf("valid page fields wrong: fm=%q body=%q", ok.fmRaw, ok.body)
	}
	if ok.newID == uuid.Nil {
		t.Error("valid page missing its new id")
	}
}

// R7-F06: an oversized title is cut and listed, not left to abort the insert.
func TestParseThicketPageFileOversizedTitle(t *testing.T) {
	pageID := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	long := strings.Repeat("L", 600)
	data := strings.Join([]string{
		"---",
		"thicket:",
		"  id: " + pageID.String(),
		`  createdAt: "2026-12-01T10:00:00Z"`,
		`  updatedAt: "2026-12-01T11:30:00Z"`,
		"  order: 1",
		"  title: \"" + long + "\"",
		"---", "", "Body.", ""}, "\n")

	pg, issue := parseThicketPageFile("Space/Long.md", []byte(data))
	if pg == nil || issue == nil {
		t.Fatalf("expected page and cleaning issue, got %v / %v", pg, issue)
	}
	if len([]rune(pg.title)) != importMaxTitle {
		t.Errorf("title not cut: len=%d", len([]rune(pg.title)))
	}
	if !strings.Contains(issue.Reason, "cleaned") {
		t.Errorf("issue reason = %q", issue.Reason)
	}
}

// R7-F06: real NUL bytes in the file are stripped from body, title and
// front-matter before parsing.
func TestParseThicketPageFileNullBytes(t *testing.T) {
	pageID := uuid.MustParse("33333333-3333-4333-8333-333333333333")
	nul := "\x00" // a real NUL byte, not the escape text \x00
	data := strings.Join([]string{
		"---",
		"thicket:",
		"  id: " + pageID.String(),
		`  createdAt: "2026-12-01T10:00:00Z"`,
		`  updatedAt: "2026-12-01T11:30:00Z"`,
		"  order: 1",
		`  title: "Nul` + nul + `Title"`,
		"---", "", "Body with " + nul + " a NUL.", ""}, "\n")

	pg, issue := parseThicketPageFile("Space/Nul.md", []byte(data))
	if pg == nil || issue == nil {
		t.Fatalf("expected page and cleaning issue, got %v / %v", pg, issue)
	}
	if strings.ContainsRune(pg.title, '\x00') || pg.title != "NulTitle" {
		t.Errorf("title not cleaned: %q", pg.title)
	}
	if strings.ContainsRune(pg.body, '\x00') || !strings.Contains(pg.body, "Body with  a NUL.") {
		t.Errorf("body not cleaned: %q", pg.body)
	}
	if !strings.Contains(issue.Reason, "cleaned") {
		t.Errorf("issue reason = %q", issue.Reason)
	}
}

// R7-F06: a NUL anywhere in the collection definition takes the
// invalid-front-matter path, and nothing of the block is applied. The escape
// written out as text holds no NUL and stays valid.
func TestParseThicketPageFileCollectionNUL(t *testing.T) {
	file := func(schema, view string) []byte {
		return []byte(strings.Join([]string{
			"---",
			"tag: alpha",
			"thicket:",
			"  id: 44444444-4444-4444-8444-444444444444",
			`  createdAt: "2026-12-01T10:00:00Z"`,
			`  updatedAt: "2026-12-01T11:30:00Z"`,
			"  collection:",
			"    schema: " + schema,
			"    views: [" + view + "]",
			"---", "", "Body.", ""}, "\n"))
	}
	const (
		okSchema = `{properties: [{key: p, name: 'n\0', type: TEXT}]}`
		okView   = `{id: a, name: 'v\u0000', type: TABLE, definition: {}}`
	)

	pg, issue := parseThicketPageFile("Space/Good.md", file(okSchema, okView))
	if issue != nil || pg.collectionSchema == nil || len(pg.collectionViews) != 1 {
		t.Fatalf("valid collection: issue = %v, page = %+v", issue, pg)
	}

	for name, data := range map[string][]byte{
		"property name":   file(`{properties: [{key: p, name: "n\0", type: TEXT}]}`, okView),
		"schema key":      file(`{"x\0": 1}`, okView),
		"view name":       file(okSchema, `{id: a, name: "v\0", type: TABLE, definition: {}}`),
		"view type":       file(okSchema, `{id: a, name: v, type: "TABLE\0", definition: {}}`),
		"view definition": file(okSchema, `{id: a, name: v, type: TABLE, definition: {groupBy: "g\0"}}`),
	} {
		pg, issue := parseThicketPageFile("Space/Bad.md", data)
		if issue == nil || !strings.Contains(issue.Reason, "invalid front-matter") {
			t.Errorf("%s: issue = %v, want invalid front-matter", name, issue)
		}
		if pg.collectionSchema != nil || pg.collectionViews != nil || pg.fmRaw != "" || pg.body != string(data) {
			t.Errorf("%s: not kept as text only: %+v", name, pg)
		}
	}
}

// R7-F08: RELATIVE export links are resolved against the page's folder and
// restored as wiki links with the imported ids; everything else stays.
func TestRewriteRelativePageLinks(t *testing.T) {
	betaID := uuid.MustParse("44444444-4444-4444-8444-444444444444")
	otherID := uuid.MustParse("55555555-5555-4555-8555-555555555555")
	byFile := map[string]*pageTree{
		"Space/Beta.md":        {file: "Space/Beta.md", title: "Beta", newID: betaID},
		"Space/Dir/My File.md": {file: "Space/Dir/My File.md", title: "My File", newID: otherID},
	}

	pg := &pageTree{file: "Space/Notes/Alpha.md", body: strings.Join([]string{
		"Up [Beta](../Beta.md) and over [My File](Dir/My%20File.md).",
		"Out [gone](https://example.com/page.md) and unknown [nope](Missing.md).",
		"Img ![alt](Beta.md) stays.", ""}, "\n")}

	got, counts := rewriteRelativePageLinks(pg, byFile)
	want := strings.Join([]string{
		"Up [[Beta|" + betaID.String() + "]] and over [My File](Dir/My%20File.md).",
		"Out [gone](https://example.com/page.md) and unknown [nope](Missing.md).",
		"Img ![alt](Beta.md) stays.", ""}, "\n")

	if got != want {
		t.Errorf("rewrite mismatch:\ngot:  %s\nwant: %s", got, want)
	}
	// R7-F15: only ../Beta.md resolves here; the unknown path and Missing.md
	// count unresolved. The image embed and the external URL are not page
	// links and never count (R7-F31).
	if counts.resolved != 1 || counts.unresolved != 2 {
		t.Errorf("counts = %+v, want 1 resolved / 2 unresolved", counts)
	}

	// Nested pages resolve up, and URL-encoded segments decode.
	pg2 := &pageTree{file: "Space/Notes/Sub/Gamma.md", body: "[Beta](../../Beta.md) and [My File](../../Dir/My%20File.md)"}
	got2, counts2 := rewriteRelativePageLinks(pg2, byFile)
	if want2 := "[Beta|" + betaID.String() + "]"; !strings.Contains(got2, want2) {
		t.Errorf("nested resolution failed: %s", got2)
	}
	if want3 := "[[My File|" + otherID.String() + "]]"; !strings.Contains(got2, want3) {
		t.Errorf("encoded path not resolved: %s", got2)
	}
	if counts2.resolved != 2 || counts2.unresolved != 0 { // both links resolve up
		t.Errorf("counts = %+v, want 2 resolved / 0 unresolved", counts2)
	}

	// A page outside any folder resolves against the archive root.
	pg3 := &pageTree{file: "Beta.md", body: "[Alpha](Notes/Alpha.md)"}
	byFile["Space/Notes/Alpha.md"] = &pageTree{file: "Space/Notes/Alpha.md", newID: otherID}
	// (not present in this archive layout; must stay alone)
	got3, counts3 := rewriteRelativePageLinks(pg3, byFile)
	if got3 != pg3.body {
		t.Errorf("unknown path was rewritten: %s", got3)
	}
	if counts3.resolved != 0 || counts3.unresolved != 1 { // the unknown path stays and counts
		t.Errorf("counts = %+v, want 0 resolved / 1 unresolved", counts3)
	}
}

// R7-F31: a target with a scheme or a leading "//" is no page link: it stays,
// uncounted, even where its path would name a page of the archive.
func TestRewriteRelativePageLinksExternal(t *testing.T) {
	byFile := map[string]*pageTree{
		"Space/host/Beta.md": {file: "Space/host/Beta.md", title: "Beta", newID: uuid.New()},
	}
	for _, target := range []string{
		"https://example.com/README.md",
		"HTTP://example.com/README.md",
		"file:///notes/README.md",
		"obsidian:README.md",
		"//example.com/README.md",
		"//host/Beta.md",
	} {
		pg := &pageTree{file: "Space/Alpha.md", body: "See [there](" + target + ")."}
		got, counts := rewriteRelativePageLinks(pg, byFile)
		if got != pg.body {
			t.Errorf("%s was rewritten: %s", target, got)
		}
		if counts != (linkCounts{}) {
			t.Errorf("%s counted as a page link: %+v", target, counts)
		}
	}
}

// R7-F08: decodeRelPath reverses EncodeRelPath segment by segment.
func TestDecodeRelPath(t *testing.T) {
	if got, ok := decodeRelPath("Dir/My%20File.md"); !ok || got != "Dir/My File.md" {
		t.Errorf("decode = %q ok=%v", got, ok)
	}
	if _, ok := decodeRelPath("Bad%2GGlyph.md"); ok {
		t.Error("bad escape accepted")
	}
	if got, _ := decodeRelPath("../Beta.md"); got != "../Beta.md" {
		t.Errorf("plain path changed: %q", got)
	}
}
