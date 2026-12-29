//go:build integration

package api_test

// The Markdown folder / Obsidian vault import end to end (MD§7): the vault
// lands under one wrapper page, folders become pages with their same-named
// .md merged in, [[…]] links resolve by file name and ![[pic.png]] becomes
// an attachment that serves its bytes.

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/transfer"
)

// buildZipBytes packs the entries into an in-memory ZIP.
func buildZipBytes(t *testing.T, entries [][2]string) string {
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
	return buf.String()
}

func TestImportMarkdownZipIntoSpace(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})

	png := []byte("\x89PNG\r\n\x1a\nfake vault picture")
	vault := buildZipBytes(t, [][2]string{
		{".obsidian/config.json", "{}"},
		{"vault/Note One.md", "---\ntags: [home]\n---\nLinks to [[Note Two]] and [[Note Two|the guide]]. Also a broken [[Missing]].\n\n![[pic.png]]\n"},
		{"vault/Note Two.md", "The second note.\n"},
		{"vault/Guides.md", "# Setup guide\n"},
		{"vault/Guides/Sub.md", "A sub guide.\n"},
		{"vault/pic.png", string(png)},
	})

	resp, body := h.importUpload(t, "vault.zip", vault, map[string]string{
		"source": "OBSIDIAN", "spaceId": targetID,
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	importJob := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, importJob); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	// R7-F15: the report carries both link outcomes — the two vault links
	// resolve, [[Missing]] stays untouched.
	resp, body = h.do(t, http.MethodGet, "/jobs/"+importJob, nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var jobDoc struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(body, &jobDoc); err != nil {
		t.Fatalf("job body: %v (%s)", err, body)
	}
	var rep struct {
		Pages           int `json:"pages"`
		LinksResolved   int `json:"linksResolved"`
		LinksUnresolved int `json:"linksUnresolved"`
	}
	if err := json.Unmarshal(jobDoc.Result, &rep); err != nil {
		t.Fatalf("result: %v (%s)", err, jobDoc.Result)
	}
	if rep.LinksResolved != 2 || rep.LinksUnresolved != 1 { // API§2.10
		t.Fatalf("links = %d resolved / %d unresolved, want 2 / 1", rep.LinksResolved, rep.LinksUnresolved)
	}

	// One wrapper page holds the whole import (MD§7.1).
	items := spaceTree(t, h, admin, targetID)
	if len(items) != 1 || !strings.HasPrefix(items[0].Title, "Imported from Obsidian ") || !items[0].HasChildren {
		t.Fatalf("tree = %+v", items)
	}
	wrapperID := items[0].ID

	vaultTree := childTree(t, h, admin, targetID, wrapperID)
	if len(vaultTree) != 1 || vaultTree[0].Title != "vault" {
		t.Fatalf("wrapper children = %+v", vaultTree)
	}
	vaultID := vaultTree[0].ID

	notes := childTree(t, h, admin, targetID, vaultID)
	if len(notes) != 3 {
		t.Fatalf("vault children = %+v", notes)
	}
	byTitle := map[string]treeItem{}
	for _, item := range notes {
		byTitle[item.Title] = item
	}
	guides, ok := byTitle["Guides"]
	if !ok || !guides.HasChildren {
		t.Fatalf("Guides missing or childless: %+v", byTitle)
	}
	guidesBody := string(mustGetPage(t, h, admin, guides.ID))
	if !strings.Contains(guidesBody, "Setup guide") {
		t.Errorf("Guides did not merge its .md: %s", guidesBody)
	}
	subTree := childTree(t, h, admin, targetID, guides.ID)
	if len(subTree) != 1 || subTree[0].Title != "Sub" {
		t.Fatalf("Guides children = %+v", subTree)
	}

	one := byTitle["Note One"]
	two, ok := byTitle["Note Two"]
	if !ok {
		t.Fatalf("notes = %+v", byTitle)
	}
	oneBody := string(mustGetPage(t, h, admin, one.ID))
	if !strings.Contains(oneBody, "[[Note Two|"+two.ID+"]]") {
		t.Errorf("plain link not resolved: %s", oneBody)
	}
	if !strings.Contains(oneBody, "[[the guide|"+two.ID+"]]") {
		t.Errorf("alias link not resolved: %s", oneBody)
	}
	// The front-matter is kept as-is, outside the body.
	var oneDoc struct {
		ContentMD      string `json:"contentMd"`
		FrontmatterRaw string `json:"frontmatterRaw"`
	}
	if err := json.Unmarshal(mustGetPage(t, h, admin, one.ID), &oneDoc); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(oneDoc.FrontmatterRaw, "tags: [home]") {
		t.Errorf("front-matter not kept: %q", oneDoc.FrontmatterRaw)
	}
	if strings.Contains(oneDoc.ContentMD, "tags:") {
		t.Errorf("front-matter leaked into the body: %q", oneDoc.ContentMD)
	}
	if !strings.Contains(oneBody, "_attachments") == false && strings.Contains(oneBody, "_attachments") {
		t.Error("unreachable")
	}

	// The embed became an attachment that serves its bytes.
	fileRe := regexp.MustCompile(`/api/v1/files/([0-9a-fA-F-]{36})/pic\.png`)
	m := fileRe.FindStringSubmatch(oneBody)
	if m == nil {
		t.Fatalf("imported page lacks the attachment link: %s", oneBody)
	}
	dlResp, dlBody := h.do(t, http.MethodGet, "/files/"+m[1]+"/pic.png", nil, admin)
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("GET new file: %d", dlResp.StatusCode)
	}
	if !bytes.Equal(dlBody, png) {
		t.Errorf("downloaded %q, want the original bytes", dlBody)
	}

	// The job report counts the imported attachment.
	_, jobBody := h.do(t, http.MethodGet, "/jobs/"+importJob, nil, admin)
	if !strings.Contains(string(jobBody), `"attachments":1`) || !strings.Contains(string(jobBody), `"pages":6`) {
		t.Errorf("job result: %s", jobBody)
	}
}

// importReport reads the result of a finished import job.
func importReport(t *testing.T, h *harness, jar *cookieJar, jobID string) transfer.ImportReport {
	t.Helper()
	resp, body := h.do(t, http.MethodGet, "/jobs/"+jobID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	var doc struct {
		Result transfer.ImportReport `json:"result"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("job body: %v (%s)", err, body)
	}
	return doc.Result
}

// R7-F06: a NUL written as a YAML escape in one file's front-matter does not
// stop the import; the file is kept as text and listed.
func TestImportMarkdownZipEscapedNUL(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)
	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})

	resp, body := h.importUpload(t, "vault.zip", buildZipBytes(t, [][2]string{
		{"Good.md", "---\ntag: alpha\n---\nThe good body.\n"},
		{"Bad.md", "---\nk: \"a\\0b\"\n---\nThe bad body.\n"},
	}), map[string]string{"source": "MARKDOWN", "spaceId": targetID}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	rep := importReport(t, h, admin, jobID)
	if rep.Pages != 3 { // the wrapper and both files
		t.Errorf("pages = %d, want 3", rep.Pages)
	}
	if len(rep.Issues) != 1 || rep.Issues[0].File != "Bad.md" ||
		!strings.Contains(rep.Issues[0].Reason, "invalid front-matter") {
		t.Errorf("issues = %+v, want Bad.md listed for its front-matter", rep.Issues)
	}
}

// R7-F06: raw NUL bytes in a file do not hide its over-long title, which is
// still cut; the import succeeds and lists the file.
func TestImportMarkdownZipDirtyLongTitle(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)
	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})

	long := strings.Repeat("L", 600)
	resp, body := h.importUpload(t, "vault.zip", buildZipBytes(t, [][2]string{
		{"Good.md", "The good body.\n"},
		{long + ".md", "a\x00b\n"},
	}), map[string]string{"source": "MARKDOWN", "spaceId": targetID}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	rep := importReport(t, h, admin, jobID)
	if len(rep.Issues) != 1 || rep.Issues[0].File != long+".md" ||
		!strings.Contains(rep.Issues[0].Reason, "cleaned") {
		t.Errorf("issues = %+v, want only the long file, cleaned", rep.Issues)
	}
	wrapper := spaceTree(t, h, admin, targetID)
	if len(wrapper) != 1 {
		t.Fatalf("target tree = %+v, want the wrapper page", wrapper)
	}
	pages := childTree(t, h, admin, targetID, wrapper[0].ID)
	if !slices.ContainsFunc(pages, func(i treeItem) bool { return i.Title == long[:500] }) {
		t.Errorf("no page has the title cut to 500 characters: %+v", pages)
	}
}

// childTree fetches one folder of the space tree.
func childTree(t *testing.T, h *harness, jar *cookieJar, spaceID, parentID string) []treeItem {
	t.Helper()
	resp, body := h.do(t, http.MethodGet, "/spaces/"+spaceID+"/tree?parentId="+parentID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	var doc struct {
		Items []treeItem `json:"items"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("tree body: %v (%s)", err, body)
	}
	return doc.Items
}

// TestImportMarkdownZipIntoPage (R7-F04): the dialog sends only parentId, so
// the importer must derive the space from that page and land the wrapper as
// its child.
func TestImportMarkdownZipIntoPage(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})

	resp, body := h.do(t, http.MethodPost, "/pages", map[string]any{
		"spaceId": targetID, "title": "Parent",
	}, admin)
	statusCode(t, resp, body, http.StatusCreated)
	var parentDoc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &parentDoc); err != nil {
		t.Fatal(err)
	}

	vault := buildZipBytes(t, [][2]string{
		{"vault/Note One.md", "One.\n"},
	})

	r, b := h.importUpload(t, "vault.zip", vault, map[string]string{
		"source":   "MARKDOWN",
		"parentId": parentDoc.ID, // no spaceId: the dialog sends only this
	}, admin)
	statusCode(t, r, b, http.StatusAccepted)
	importJob := jsonField(t, b, "jobId")
	if status := waitForJob(t, h, admin, importJob); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	// The space root still holds only the parent; the wrapper is its child.
	items := spaceTree(t, h, admin, targetID)
	if len(items) != 1 || items[0].Title != "Parent" {
		t.Fatalf("space root = %+v", items)
	}
	kids := childTree(t, h, admin, targetID, parentDoc.ID)
	if len(kids) != 1 || !strings.HasPrefix(kids[0].Title, "Imported Markdown ") {
		t.Fatalf("wrapper not a child of the parent page: %+v", kids)
	}
}

// R7-F36: a listed file whose ZIP entry name carries a NUL byte must not
// strand the job: the pages import with their titles cleaned, the report's
// file names are cleaned too, and the result — stored in jsonb, which
// refuses a NUL — saves.
func TestImportMarkdownZipNulEntryName(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)
	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})

	resp, body := h.importUpload(t, "vault.zip", buildZipBytes(t, [][2]string{
		{"Good.md", "The good body.\n"},
		{"a\x00b.md", "cleaned title page\n"},
	}), map[string]string{"source": "MARKDOWN", "spaceId": targetID}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	rep := importReport(t, h, admin, jobID)
	if rep.Pages != 3 { // the wrapper and both files
		t.Errorf("pages = %d, want 3", rep.Pages)
	}
	if len(rep.Issues) != 1 || rep.Issues[0].File != "ab.md" {
		t.Errorf("issues = %+v, want the cleaned file name ab.md listed", rep.Issues)
	}
	// The wrapper holds both pages, the NUL page under its cleaned title.
	items := spaceTree(t, h, admin, targetID)
	if len(items) != 1 {
		t.Fatalf("space root = %+v", items)
	}
	kids := childTree(t, h, admin, targetID, items[0].ID)
	titles := map[string]bool{}
	for _, kid := range kids {
		titles[kid.Title] = true
	}
	if !titles["ab"] || !titles["Good"] {
		t.Errorf("wrapper children = %+v", kids)
	}
}

// R7-F35: a folder without a .md of its own becomes a page titled after the
// folder name. An over-long name, a NUL byte or invalid UTF-8 in it must be
// cleaned and listed, not fail the whole import.
func TestImportMarkdownZipBadFolderNames(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)
	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})

	long := strings.Repeat("L", 600)
	resp, body := h.importUpload(t, "vault.zip", buildZipBytes(t, [][2]string{
		{"Good.md", "The good body.\n"},
		{long + "/Child.md", "kid\n"},
		{"Bad\x00Folder/Child.md", "kid\n"},
		{"caf\xe9Folder/Child.md", "kid\n"},
	}), map[string]string{"source": "MARKDOWN", "spaceId": targetID}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	rep := importReport(t, h, admin, jobID)
	if rep.Pages != 8 { // the wrapper, Good and the three folders with their children
		t.Errorf("pages = %d, want 8", rep.Pages)
	}
	// Each bad folder is listed under its name, cleaned of NUL / invalid UTF-8.
	listed := map[string]bool{}
	for _, iss := range rep.Issues {
		listed[iss.File] = true
		if !strings.Contains(iss.Reason, "cleaned") {
			t.Errorf("issue reason = %q", iss.Reason)
		}
	}
	for _, want := range []string{long, "BadFolder", "cafFolder"} {
		if !listed[want] {
			t.Errorf("folder %q not listed; issues = %+v", want, rep.Issues)
		}
	}
}
