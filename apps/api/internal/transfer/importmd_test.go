package transfer

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/file"
)

// The Markdown/Obsidian parse half (MD§7): folders become pages with their
// same-named .md merged in, .obsidian stays out, front-matter is kept as-is
// and an invalid block is kept as text.
func TestParseMdZip(t *testing.T) {
	zr := buildZip(t, [][2]string{
		{".obsidian/config.json", "{}"},
		{"vault/.hidden/page.md", "hidden"},
		{"vault/Note One.md", "---\ntags: [home]\n---\nBody text\n"},
		{"vault/Guides.md", "# Setup guide\n"},
		{"vault/Guides/Sub.md", "sub\n"},
		{"vault/Guides/Deep/Kept.md", "deep\n"},
		{"vault/Bad.md", "---\nnot: a: mapping\n---\nkept as text\n"},
		{"vault/pic.png", "picture bytes"},
	})

	parsed, err := parseMdZip(zr)
	if err != nil {
		t.Fatal(err)
	}

	byTitle := map[string]*pageTree{}
	var walk func(pages []*pageTree)
	walk = func(pages []*pageTree) {
		for _, pg := range pages {
			byTitle[pg.title] = pg
			walk(pg.children)
		}
	}
	walk(parsed.trees)

	if _, ok := byTitle[".obsidian"]; ok {
		t.Error("the .obsidian directory became a page")
	}
	if _, ok := byTitle[".hidden"]; ok {
		t.Error("a hidden directory became a page")
	}
	if len(parsed.trees) != 1 || parsed.trees[0].title != "vault" {
		t.Fatalf("roots = %d (%s)", len(parsed.trees), parsed.trees[0].title)
	}
	// The folder with the same-named .md merged into it.
	guides := byTitle["Guides"]
	if guides == nil || len(guides.children) != 2 {
		t.Fatalf("Guides = %+v", guides)
	}
	if !strings.Contains(guides.body, "Setup guide") {
		t.Errorf("Guides did not merge its .md: %q", guides.body)
	}
	if byTitle["vault"] == nil {
		t.Error("the vault root did not become a page")
	}
	// An empty folder would only show up as a dir entry; the vault root's
	// sibling check above covers the tree shape.

	one := byTitle["Note One"]
	if one == nil || !strings.Contains(string(one.fmRaw), "tags: [home]") || one.body != "Body text\n" {
		t.Errorf("Note One = %+v body %q fm %q", one, one.body, one.fmRaw)
	}
	// Invalid front-matter: the whole file kept as text (MD§7.1).
	bad := byTitle["Bad"]
	if bad == nil || !strings.Contains(bad.body, "not: a: mapping") || bad.fmRaw != "" {
		t.Errorf("Bad = %+v body %q", bad, bad.body)
	}
	found := false
	for _, issue := range parsed.report.Issues {
		if strings.Contains(issue.Reason, "invalid front-matter") {
			found = true
		}
	}
	if !found {
		t.Errorf("issues = %+v", parsed.report.Issues)
	}
	if parsed.trees[0].children == nil {
		t.Error("vault has no children")
	}
}

// The embed pass (MD§7): ![[pic.png]] becomes an image URL under a new file
// id; a missing target is listed and left as it is; an oversized target is
// skipped and listed.
func TestPlanMdEmbeds(t *testing.T) {
	const pic = "vault/img/diagram.png"
	zr := buildZip(t, [][2]string{
		{"vault/Note.md", "![[diagram.png|300]]\n![[vault/img/diagram.png]]\n![[gone.png]]\n![[big.png]]\n"},
		{pic, "\x89PNG\r\n\x1a\npicture bytes"},
		{"vault/big.png", strings.Repeat("x", 200)},
	})
	parsed, err := parseMdZip(zr)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{files: file.New(nil, nil, 100)}
	tasks, issues := s.planMdEmbeds(parsed.trees, parsed.filesByPath, parsed.filesByBase)

	if len(tasks) != 1 || tasks[0].filename != "diagram.png" {
		t.Fatalf("tasks = %+v", tasks)
	}
	if tasks[0].id == uuid.Nil {
		t.Error("the task carries no id")
	}
	reasons := map[string]string{}
	for _, issue := range issues {
		reasons[issue.Reason] = issue.File
	}
	if reasons["file not found, link left as is"] != "gone.png" {
		t.Errorf("issues = %+v", issues)
	}
	if reasons["oversized, skipped"] != "big.png" {
		t.Errorf("issues = %+v", issues)
	}

	// The resolved embeds became image URLs, one id per page and file.
	var body string
	var walk func(pages []*pageTree)
	walk = func(pages []*pageTree) {
		for _, pg := range pages {
			body += pg.body
			walk(pg.children)
		}
	}
	walk(parsed.trees)
	if !strings.Contains(body, "](/api/v1/files/"+tasks[0].id.String()+"/diagram.png)") {
		t.Errorf("embed not rewritten: %s", body)
	}
	if !strings.Contains(body, "![[gone.png]]") {
		t.Errorf("missing-target embed changed: %s", body)
	}
	if strings.Count(body, "/diagram.png)") != 2 {
		t.Errorf("the two embeds do not share one id: %s", body)
	}
}

// R7-F23 / MD§7: the attachment index keeps full paths and base names in
// separate maps, so a file name two entries share resolves by the shortest
// path — never by archive order.
func TestParseMdZipSharedBaseNameShortestPath(t *testing.T) {
	zr := buildZip(t, [][2]string{
		{"Note.md", "page\n"},
		{"pic.png", "ROOT BYTES"},             // the shortest path, listed first in the archive
		{"deep/nested/pic.png", "DEEP BYTES"}, // listed after it
	})
	parsed, err := parseMdZip(zr)
	if err != nil {
		t.Fatal(err)
	}

	root, ok := parsed.filesByPath["pic.png"] // the full-path map holds both
	if !ok || root.Name != "pic.png" {
		t.Fatalf("full path \"pic.png\" -> %+v", parsed.filesByPath["pic.png"])
	}
	if deep, ok := parsed.filesByPath["deep/nested/pic.png"]; !ok || deep.Name != "deep/nested/pic.png" {
		t.Fatalf("full path \"deep/nested/pic.png\" -> %+v", parsed.filesByPath["deep/nested/pic.png"])
	}

	base := parsed.filesByBase["pic.png"] // R7-F23: shortest path wins, not the last entry
	if base == nil || base.Name != "pic.png" {
		t.Fatalf("base name \"pic.png\" -> %v, want the root file", func() string {
			if base == nil {
				return "<nil>"
			}
			return base.Name
		}())
	}

	if f := resolveMdFile(parsed.filesByPath, parsed.filesByBase, "deep/nested/pic.png"); f == nil || f.Name != "deep/nested/pic.png" {
		t.Errorf("full-path target resolved to %v", f)
	}
	if f := resolveMdFile(parsed.filesByPath, parsed.filesByBase, "pic.png"); f == nil || f.Name != "pic.png" {
		t.Errorf("base-name target resolved to %v, want the shortest path", f)
	}
}

// The link pass (MD§7, MD§3.1): [[target]] and [[target|alias]] resolve by
// path or file name; Thicket UUID targets and unknown links stay.
func TestRewriteMdLinks(t *testing.T) {
	const oneID = "11111111-1111-1111-1111-111111111111"
	zr := buildZip(t, [][2]string{
		{"vault/Note One.md", "body"},
		{"vault/Guides/Deep.md", "body"},
	})
	parsed, err := parseMdZip(zr)
	if err != nil {
		t.Fatal(err)
	}
	// Force the ids the test knows.
	var walk func(pages []*pageTree)
	walk = func(pages []*pageTree) {
		for _, pg := range pages {
			if pg.title == "Note One" {
				pg.newID = uuid.MustParse(oneID)
			}
			walk(pg.children)
		}
	}
	walk(parsed.trees)
	ids := map[string]uuid.UUID{}
	for _, pg := range parsed.trees {
		collectMdPageIDs(ids, pg, "")
	}

	body := "Plain [[Note One]] and [[note one|the guide]] and [[Note One#setup]],\n" +
		"thicket [[Note One|" + oneID + "]] and unknown [[Nope]] stay as they are.\n"
	got, counts := rewriteMdLinks(body, ids)

	if !strings.Contains(got, "[[Note One|"+oneID+"]]") {
		t.Errorf("plain link not resolved: %s", got)
	}
	if !strings.Contains(got, "[[the guide|"+oneID+"]]") {
		t.Errorf("alias link not resolved: %s", got)
	}
	if strings.Contains(got, "#setup|") {
		t.Errorf("heading text survived in a resolved link: %s", got)
	}
	if !strings.Contains(got, "[[Nope]]") {
		t.Errorf("unknown link changed: %s", got)
	}
	// R7-F15: the plain, alias and heading links resolve; the Thicket UUID
	// target and the unknown page stay untouched.
	if counts.resolved != 3 || counts.unresolved != 2 {
		t.Errorf("counts = %+v, want 3 resolved / 2 unresolved", counts)
	}
	// The resolved plain, alias and heading link, plus the untouched Thicket
	// target: four occurrences of the id.
	if n := strings.Count(got, oneID); n != 4 {
		t.Errorf("id count = %d, want 4: %s", n, got)
	}
}

// R7-F13: [[Projects/Plan]] resolves through the folder path even when the
// folder carries no Projects.md of its own: a page without a file uses its
// title (the folder name) for the path segment.
func TestCollectMdPageIDsFolderWithoutFile(t *testing.T) {
	const planID = "66666666-6666-4666-8666-666666666666"
	plan := &pageTree{file: "Projects/Plan.md", title: "Plan", newID: uuid.MustParse(planID)}
	projects := &pageTree{title: "Projects", children: []*pageTree{plan}} // no file

	ids := map[string]uuid.UUID{}
	collectMdPageIDs(ids, projects, "")

	gotID, ok := resolveMdPage(ids, "Projects/Plan") // the folder path must be registered
	if !ok || gotID != uuid.MustParse(planID) {
		t.Fatalf("resolveMdPage(Projects/Plan) = %v / %v, want the plan id", gotID, ok)
	}

	body := "See [[Projects/Plan]] for details."
	got, counts := rewriteMdLinks(body, ids)
	if want := "[[Plan|" + planID + "]]"; !strings.Contains(got, want) {
		t.Errorf("folder link not rewritten: %s", got)
	}
	if strings.Contains(got, "[[Projects/Plan]]") {
		t.Errorf("folder link left alone: %s", got)
	}
	if counts.resolved != 1 || counts.unresolved != 0 { // R7-F15
		t.Errorf("counts = %+v, want 1 resolved / 0 unresolved", counts)
	}

	// A folder that does carry its .md sibling resolves the same way.
	planB := &pageTree{file: "Archive/Plan.md", title: "Plan B"}
	archive := &pageTree{file: "Archive.md", title: "Archive", children: []*pageTree{planB}}
	ids2 := map[string]uuid.UUID{}
	collectMdPageIDs(ids2, archive, "")
	if _, ok := resolveMdPage(ids2, "Archive/Plan"); !ok {
		t.Error("folder path with a same-named .md does not resolve")
	}
}
