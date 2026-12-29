//go:build integration

package api_test

// The Thicket ZIP import end to end (MD§7): a space export imported into a
// chosen target space and into spaces recreated from the archive, with the
// link remap, the restored timestamps and the " (2)" clash suffix.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/transfer"
	"github.com/google/uuid"
)

// bigThicketZip builds a valid single-space Thicket archive (MD§6): one page,
// its _space.yaml and one stored, uncompressed attachment entry of size bytes.
// The archive is well over 1 MiB whenever the blob puts it there, which is what
// exercises the body cap of POST /imports (R7-F01).
func bigThicketZip(t *testing.T, spaceName string, size int) []byte {
	t.Helper()

	pageID, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	pageFile, err := transfer.RenderPageFile(transfer.PageFile{
		ID:        pageID.String(),
		Title:     "Big File",
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
		Order:     1,
		FileName:  "Big File",
		ContentMd: "Bulk data.\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	spaceYAML, err := transfer.RenderSpaceYAML(spaceName, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	blob := make([]byte, size)
	if _, err := rand.Read(blob); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(name string, data []byte, method uint16) {
		t.Helper()
		hdr := &zip.FileHeader{Name: name, Method: method}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	writeEntry("export/"+spaceName+"/_space.yaml", []byte(spaceYAML), zip.Deflate)
	writeEntry("export/"+spaceName+"/Big File.md", []byte(pageFile), zip.Deflate)
	// Stored: the entry keeps its full size inside the archive.
	writeEntry("export/"+spaceName+"/_attachments/"+uuid.Must(uuid.NewV7()).String()+"-blob.bin", blob, zip.Store)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// The body cap of POST /imports is THICKET_MAX_IMPORT_MB plus multipart slack,
// not the 1 MiB JSON cap (CFG §1.1): a valid archive well over that is accepted
// when the limit allows it, and answered with the same error as an oversized
// file upload (413 PAYLOAD_TOO_LARGE) when it does not.
func TestImportArchiveOverJSONCap(t *testing.T) {
	// About 3 MiB of incompressible data, stored uncompressed.
	const blobSize = 3 << 20

	t.Run("within the import limit", func(t *testing.T) {
		h := newExportHarnessWith(t, exportOpts{maxImport: 8 << 20})
		admin := newJar()
		runSetup(t, h, admin)

		spaceID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})
		resp, body := h.importUpload(t, "big.zip", string(bigThicketZip(t, "Bulk", blobSize)), map[string]string{
			"source": "THICKET", "spaceId": spaceID,
		}, admin)
		statusCode(t, resp, body, http.StatusAccepted)

		jobID := jsonField(t, body, "jobId")
		if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
			t.Fatalf("import job status = %s", status)
		}
	})

	t.Run("over the import limit", func(t *testing.T) {
		h := newExportHarnessWith(t, exportOpts{maxImport: 1024 * 1024}) // small
		admin := newJar()
		runSetup(t, h, admin)

		spaceID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})
		resp, body := h.importUpload(t, "big.zip", string(bigThicketZip(t, "Bulk", blobSize)), map[string]string{
			"source": "THICKET", "spaceId": spaceID,
		}, admin)
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413 (%s)", resp.StatusCode, body)
		}
		if !strings.Contains(string(body), "PAYLOAD_TOO_LARGE") {
			t.Errorf("body lacks the upload error code: %s", body)
		}
	})
}

// newSpacePage creates one page in spaceID and returns its id.
func newSpacePage(t *testing.T, h *harness, jar *cookieJar, spaceID, title string, fields map[string]any) string {
	t.Helper()
	body := map[string]any{"spaceId": spaceID, "title": title}
	for k, v := range fields {
		body[k] = v
	}
	resp, payload := h.do(t, http.MethodPost, "/pages", body, jar)
	statusCode(t, resp, payload, http.StatusCreated)
	return jsonField(t, payload, "id")
}

// exportSpace runs a SPACE export and returns the archive bytes.
func exportSpace(t *testing.T, h *harness, jar *cookieJar, spaceID string) []byte {
	t.Helper()
	resp, body := h.do(t, http.MethodPost, "/exports", map[string]any{
		"scope": "SPACE", "spaceId": spaceID, "format": "MARKDOWN_ZIP",
	}, jar)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, jar, jobID); status != "SUCCEEDED" {
		t.Fatalf("export job status = %s", status)
	}
	dlResp, dlBody := h.do(t, http.MethodGet, "/exports/"+jobID+"/download", nil, jar)
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("download: %d", dlResp.StatusCode)
	}
	return dlBody
}

// treeItem is one entry of GET /spaces/{id}/tree.
type treeItem struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	HasChildren  bool   `json:"hasChildren"`
	IsCollection bool   `json:"isCollection"`
}

func spaceTree(t *testing.T, h *harness, jar *cookieJar, spaceID string) []treeItem {
	t.Helper()
	resp, body := h.do(t, http.MethodGet, "/spaces/"+spaceID+"/tree", nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	var doc struct {
		Items []treeItem `json:"items"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("tree body: %v (%s)", err, body)
	}
	return doc.Items
}

// The import into a chosen space (MD§7.1): the single space folder's pages
// land directly under the target, the [[…|uuid]] link points at the imported
// page and createdAt/updatedAt survive the round trip.
func TestImportThicketZipIntoSpace(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	srcID := createSpaceReq(t, h, admin, map[string]any{"name": "Source"})
	rootID := newSpacePage(t, h, admin, srcID, "Getting Started", nil)
	childID := newSpacePage(t, h, admin, srcID, "Child", map[string]any{"parentId": rootID})
	content := fmt.Sprintf("See [[Child|%s]].\n", childID)
	resp, body := h.do2(t, http.MethodPut, "/pages/"+rootID, map[string]any{
		"title": "Getting Started", "contentMd": content,
	}, admin, `"1"`)
	statusCode(t, resp, body, http.StatusOK)

	archive := exportSpace(t, h, admin, srcID)

	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})
	resp, body = h.importUpload(t, "export.zip", string(archive), map[string]string{
		"source": "THICKET", "spaceId": targetID,
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	importJob := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, importJob); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	// The imported tree: Getting Started with its Child below it.
	items := spaceTree(t, h, admin, targetID)
	if len(items) != 1 || items[0].Title != "Getting Started" || !items[0].HasChildren {
		t.Fatalf("target tree = %+v", items)
	}
	importedRoot := items[0].ID
	resp, body = h.do(t, http.MethodGet, "/spaces/"+targetID+"/tree?parentId="+importedRoot, nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var childDoc struct {
		Items []treeItem `json:"items"`
	}
	if err := json.Unmarshal(body, &childDoc); err != nil {
		t.Fatalf("child tree: %v", err)
	}
	if len(childDoc.Items) != 1 || childDoc.Items[0].Title != "Child" {
		t.Fatalf("children = %+v", childDoc.Items)
	}
	importedChild := childDoc.Items[0].ID

	// The link points at the imported Child, and the page_links row follows.
	resp, body = h.do(t, http.MethodGet, "/pages/"+importedRoot, nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), "[[Child|"+importedChild+"]]") {
		t.Errorf("imported content lacks the remapped link: %s", body)
	}
	if !strings.Contains(string(body), `"pageId":"`+importedChild+`"`) {
		t.Errorf("imported links lack the Child: %s", body)
	}

	// The timestamps and the author survived the import (MD§7).
	var srcPage, impPage map[string]any
	if err := json.Unmarshal(mustGetPage(t, h, admin, rootID), &srcPage); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(mustGetPage(t, h, admin, importedRoot), &impPage); err != nil {
		t.Fatal(err)
	}
	// The export format writes RFC 3339 to the second, so the restored
	// timestamps are second-precision copies of the source ones (MD§7
	// exempts timestamps from the round-trip equality anyway).
	for _, field := range []string{"createdAt", "updatedAt"} {
		src, err := time.Parse(time.RFC3339Nano, srcPage[field].(string))
		if err != nil {
			t.Fatalf("src %s: %v", field, err)
		}
		imp, err := time.Parse(time.RFC3339Nano, impPage[field].(string))
		if err != nil {
			t.Fatalf("imported %s: %v", field, err)
		}
		if !src.Truncate(time.Second).Equal(imp) {
			t.Errorf("%s: src %s, imported %s", field, srcPage[field], impPage[field])
		}
	}
	if impPage["createdBy"] != userIDOf(t, h, "ann") {
		t.Errorf("createdBy = %v, want the importing admin", impPage["createdBy"])
	}
}

func mustGetPage(t *testing.T, h *harness, jar *cookieJar, pageID string) []byte {
	t.Helper()
	resp, body := h.do(t, http.MethodGet, "/pages/"+pageID, nil, jar)
	statusCode(t, resp, body, http.StatusOK)
	return body
}

// The admin recreation path (MD§7.1): a workspace export imported without a
// target recreates every space PRIVATE with the importer as owner, and a
// taken name gets a " (2)" suffix.
func TestImportThicketZipRecreateSpaces(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	docsID := createSpaceReq(t, h, admin, map[string]any{"name": "Docs"})
	newSpacePage(t, h, admin, docsID, "Guide", nil)
	notesID := createSpaceReq(t, h, admin, map[string]any{"name": "Notes"})
	newSpacePage(t, h, admin, notesID, "Todo", nil)

	// A workspace export carries both spaces.
	resp, body := h.do(t, http.MethodPost, "/exports", map[string]any{
		"scope": "WORKSPACE", "format": "MARKDOWN_ZIP",
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	workspaceJob := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, workspaceJob); status != "SUCCEEDED" {
		t.Fatalf("workspace export status = %s", status)
	}
	dlResp, archive := h.do(t, http.MethodGet, "/exports/"+workspaceJob+"/download", nil, admin)
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("download: %d", dlResp.StatusCode)
	}

	// "Docs" is taken already: the recreated space becomes "Docs (2)".
	createSpaceReq(t, h, admin, map[string]any{"name": "Docs"})
	resp, body = h.importUpload(t, "export.zip", string(archive), map[string]string{
		"source": "THICKET",
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	importJob := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, importJob); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	// The recreated spaces exist, PRIVATE, and carry the imported pages.
	resp, body = h.do(t, http.MethodGet, "/spaces", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	recreated := map[string]string{} // name -> id
	var spaceList struct {
		Items []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			Visibility string `json:"visibility"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &spaceList); err != nil {
		t.Fatalf("spaces: %v", err)
	}
	for _, it := range spaceList.Items {
		recreated[it.Name] = it.ID
		if it.Name == "Docs (2)" || it.Name == "Notes" {
			if it.Visibility != "PRIVATE" {
				t.Errorf("space %q visibility = %q, want PRIVATE", it.Name, it.Visibility)
			}
		}
	}
	docs2, okDocs := recreated["Docs (2)"]
	notes, okNotes := recreated["Notes"]
	if !okDocs || !okNotes {
		t.Fatalf("recreated spaces missing: %v", recreated)
	}
	items := spaceTree(t, h, admin, docs2)
	if len(items) != 1 || items[0].Title != "Guide" {
		t.Errorf("Docs (2) tree = %+v", items)
	}
	items = spaceTree(t, h, admin, notes)
	if len(items) != 1 || items[0].Title != "Todo" {
		t.Errorf("Notes tree = %+v", items)
	}

	// The importer owns the recreated spaces.
	var owner string
	err := h.pool.QueryRow(context.Background(),
		`SELECT user_id FROM space_members WHERE space_id = $1 AND role_key = 'OWNER'`,
		docs2).Scan(&owner)
	if err != nil {
		t.Fatalf("owner check: %v", err)
	}
	if owner != userIDOf(t, h, "ann") {
		t.Errorf("Docs (2) owner = %s, want the importing admin", owner)
	}
}

// R7-F22: uniqueness is checked against every live name, not only the ones
// being imported — with "Docs" and "Docs (2)" already taken, the recreated
// space must become "Docs (3)", not a second "Docs (2)".
func TestImportThicketZipRecreateSpaceTripleClash(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	docsID := createSpaceReq(t, h, admin, map[string]any{"name": "Docs"})
	newSpacePage(t, h, admin, docsID, "Guide", nil)

	// Both the base name and its first suffix are taken already.
	createSpaceReq(t, h, admin, map[string]any{"name": "Docs (2)"})

	resp, body := h.do(t, http.MethodPost, "/exports", map[string]any{
		"scope": "SPACE", "format": "MARKDOWN_ZIP", "spaceId": docsID,
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	exportJob := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, exportJob); status != "SUCCEEDED" {
		t.Fatalf("export job status = %s", status)
	}
	dlResp, archive := h.do(t, http.MethodGet, "/exports/"+exportJob+"/download", nil, admin)
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("download: %d", dlResp.StatusCode)
	}

	resp, body = h.importUpload(t, "export.zip", string(archive), map[string]string{
		"source": "THICKET",
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	importJob := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, importJob); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	resp, body = h.do(t, http.MethodGet, "/spaces", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var spaceList struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &spaceList); err != nil {
		t.Fatalf("spaces: %v", err)
	}
	count := map[string]int{} // R7-F22: duplicates must be impossible after import
	var docs3ID string
	for _, it := range spaceList.Items {
		count[it.Name]++
		if strings.HasPrefix(it.Name, "Docs") && it.ID != docsID { // the recreated one
			docs3ID = it.ID
		}
	}
	if count["Docs (2)"] != 1 { // the bug: a second "Docs (2)" was created
		t.Fatalf("spaces named \"Docs (2)\" = %d, want 1: %+v", count["Docs (2)"], spaceList.Items)
	}
	if docs3ID == "" { // the recreated space must have taken "Docs (3)"
		t.Fatalf("recreated space missing or misnamed: %+v", spaceList.Items)
	}
	items := spaceTree(t, h, admin, docs3ID)
	if len(items) != 1 || items[0].Title != "Guide" {
		t.Errorf("recreated space tree = %+v", items)
	}
}

// R7-F32: a space name or description over its limit, or holding a NUL, is cut
// or cleaned and listed; it does not fail the import. The name keeps to 100
// characters with a clash suffix too.
func TestImportThicketZipLongSpaceName(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	exact := strings.Repeat("é", 100)
	createSpaceReq(t, h, admin, map[string]any{"name": exact})

	resp, body := h.importUpload(t, "names.zip", buildZipBytes(t, [][2]string{
		{"Export/Long/_space.yaml", "name: " + strings.Repeat("n", 150) + "\ndescription: " + strings.Repeat("d", 1200) + "\n"},
		{"Export/Taken/_space.yaml", "name: " + exact + "\n"},
		{"Export/Nul/_space.yaml", "name: \"a\\0b\"\ndescription: \"c\\0d\"\n"},
		{"Export/" + strings.Repeat("f", 110) + "/Page.md", "No space file here.\n"},
		{"Export/Fine/_space.yaml", "name: Fine\ndescription: Short\n"},
	}), map[string]string{"source": "THICKET"}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	resp, body = h.do(t, http.MethodGet, "/spaces", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var spaces struct {
		Items []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &spaces); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, sp := range spaces.Items {
		got[sp.Name] = sp.Description
	}
	for name, description := range map[string]string{
		strings.Repeat("n", 100):         strings.Repeat("d", 1000),
		strings.Repeat("é", 96) + " (2)": "",
		"ab":                             "cd",
		strings.Repeat("f", 100):         "",
		"Fine":                           "Short",
	} {
		if d, ok := got[name]; !ok || d != description {
			t.Errorf("space %q: found %v, description of %d characters, want %d", name, ok, len(d), len(description))
		}
	}

	// One issue per changed space, none for the clean one.
	var files []string
	for _, issue := range importReport(t, h, admin, jobID).Issues {
		if strings.Contains(issue.Reason, "space name") {
			files = append(files, issue.File)
		}
	}
	slices.Sort(files)
	want := []string{
		"Export/Long/_space.yaml", "Export/Nul/_space.yaml", "Export/Taken/_space.yaml",
		"Export/" + strings.Repeat("f", 110),
	}
	if !slices.Equal(files, want) {
		t.Errorf("space issues = %q, want %q", files, want)
	}
}

// R7-F33: an icon over 32 characters, or holding a NUL, is dropped and listed,
// for pages and spaces; it does not fail the import. An icon of exactly 32
// characters stays. The same archive is imported both ways: into recreated
// spaces, and into a target, where each space's wrapper page takes its icon.
func TestImportThicketZipBadIcons(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	exact, long := strings.Repeat("é", 32), strings.Repeat("i", 33)
	page := func(icon string) string {
		return "---\nthicket:\n  id: " + mustV7(t) + "\n  icon: " + icon +
			"\n  createdAt: \"2026-12-01T10:00:00Z\"\n  updatedAt: \"2026-12-01T10:00:00Z\"\n  order: 1\n---\n\nBody.\n"
	}
	archive := buildZipBytes(t, [][2]string{
		{"Export/Fine/_space.yaml", "name: Fine\nicon: " + exact + "\n"},
		{"Export/Fine/PageFine.md", page(exact)},
		{"Export/Fine/PageLong.md", page(long)},
		{"Export/Fine/PageNul.md", page(`"a\0b"`)},
		{"Export/Long/_space.yaml", "name: Long\nicon: " + long + "\n"},
		{"Export/Nul/_space.yaml", "name: Nul\nicon: \"a\\0b\"\n"},
	})
	wantIssues := []string{
		"Export/Fine/PageLong.md", "Export/Fine/PageNul.md",
		"Export/Long/_space.yaml", "Export/Nul/_space.yaml",
	}
	runImport := func(fields map[string]string) {
		t.Helper()
		resp, body := h.importUpload(t, "icons.zip", archive, fields, admin)
		statusCode(t, resp, body, http.StatusAccepted)
		jobID := jsonField(t, body, "jobId")
		if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
			t.Fatalf("import into %v: job status = %s", fields, status)
		}
		var files []string
		for _, issue := range importReport(t, h, admin, jobID).Issues {
			if !strings.Contains(issue.Reason, "icon") {
				t.Errorf("issue %+v does not name the icon", issue)
			}
			files = append(files, issue.File)
		}
		slices.Sort(files)
		if !slices.Equal(files, wantIssues) {
			t.Errorf("issues = %q, want %q", files, wantIssues)
		}
	}
	// items decodes a listing into name or title -> icon.
	items := func(path string) (icons, ids map[string]string) {
		t.Helper()
		resp, body := h.do(t, http.MethodGet, path, nil, admin)
		statusCode(t, resp, body, http.StatusOK)
		var doc struct {
			Items []struct {
				ID    string  `json:"id"`
				Name  string  `json:"name"`
				Title string  `json:"title"`
				Icon  *string `json:"icon"`
			} `json:"items"`
		}
		if err := json.Unmarshal(body, &doc); err != nil {
			t.Fatal(err)
		}
		icons, ids = map[string]string{}, map[string]string{}
		for _, it := range doc.Items {
			icon := ""
			if it.Icon != nil {
				icon = *it.Icon
			}
			icons[it.Name+it.Title], ids[it.Name+it.Title] = icon, it.ID
		}
		return icons, ids
	}
	check := func(what string, got, want map[string]string) {
		t.Helper()
		for name, icon := range want {
			if g, ok := got[name]; !ok || g != icon {
				t.Errorf("%s %s: found %v, icon %q, want %q", what, name, ok, g, icon)
			}
		}
	}
	wantSpaces := map[string]string{"Fine": exact, "Long": "", "Nul": ""}
	wantPages := map[string]string{"PageFine": exact, "PageLong": "", "PageNul": ""}

	runImport(map[string]string{"source": "THICKET"})
	icons, ids := items("/spaces")
	check("space", icons, wantSpaces)
	icons, _ = items("/spaces/" + ids["Fine"] + "/tree")
	check("page", icons, wantPages)

	target := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})
	runImport(map[string]string{"source": "THICKET", "spaceId": target})
	icons, _ = items("/spaces/" + target + "/tree")
	check("wrapper page", icons, wantSpaces)
}

// The attachment import (MD§6, MD§7.1): the export's relative
// _attachments link comes back as an instance URL under a new file id, the
// bytes serve from the importing instance and the report counts them.
func TestImportThicketZipAttachments(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	srcID := createSpaceReq(t, h, admin, map[string]any{"name": "Source"})
	pageID := newSpacePage(t, h, admin, srcID, "Rack Photos", nil)

	png := []byte("\x89PNG\r\n\x1a\nfake diagram bytes, not a real png")
	resp, body := upload(t, h, admin, "diagram.png", png, pageID)
	statusCode(t, resp, body, http.StatusCreated)
	srcFileID := jsonField(t, body, "id")

	content := "Before\n\n![diagram](/api/v1/files/" + srcFileID + "/diagram.png)\n"
	resp, body = h.do2(t, http.MethodPut, "/pages/"+pageID, map[string]any{
		"title": "Rack Photos", "contentMd": content,
	}, admin, `"1"`)
	statusCode(t, resp, body, http.StatusOK)

	archive := exportSpace(t, h, admin, srcID)
	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})
	resp, body = h.importUpload(t, "export.zip", string(archive), map[string]string{
		"source": "THICKET", "spaceId": targetID,
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	importJob := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, importJob); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	items := spaceTree(t, h, admin, targetID)
	if len(items) != 1 || items[0].Title != "Rack Photos" {
		t.Fatalf("tree = %+v", items)
	}
	imported := string(mustGetPage(t, h, admin, items[0].ID))

	fileRe := regexp.MustCompile(`/api/v1/files/([0-9a-fA-F-]{36})/diagram\.png`)
	m := fileRe.FindStringSubmatch(imported)
	if m == nil {
		t.Fatalf("imported page lacks the attachment link: %s", imported)
	}
	newFileID := m[1]
	if newFileID == srcFileID {
		t.Error("the import kept the source file id")
	}
	if strings.Contains(imported, "_attachments") {
		t.Errorf("the relative attachment link survived: %s", imported)
	}

	// The new file serves the original bytes.
	dlResp, dlBody := h.do(t, http.MethodGet, "/files/"+newFileID+"/diagram.png", nil, admin)
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("GET new file: %d", dlResp.StatusCode)
	}
	if !bytes.Equal(dlBody, png) {
		t.Errorf("downloaded %q, want the original bytes", dlBody)
	}

	// The job report counts the imported attachment.
	_, jobBody := h.do(t, http.MethodGet, "/jobs/"+importJob, nil, admin)
	if !strings.Contains(string(jobBody), `"attachments":1`) || !strings.Contains(string(jobBody), `"pages":1`) {
		t.Errorf("job result: %s", jobBody)
	}
}

// The collection round trip (MD§6, MD§7): a converted page with its schema,
// views and rows exports and imports back into a working collection — the
// page carries is_collection, the schema and views come back with new ids
// and the thicket-view block in the body points at the imported view.
func TestImportThicketZipCollectionsRoundTrip(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	srcID := createSpaceReq(t, h, admin, map[string]any{"name": "Source"})
	collID := newSpacePage(t, h, admin, srcID, "Projects", nil)

	resp, body := h.do(t, http.MethodPost, "/pages/"+collID+"/collection", nil, admin)
	statusCode(t, resp, body, http.StatusOK)

	resp, body = h.do2(t, http.MethodPut, "/collections/"+collID+"/schema", map[string]any{
		"schema": map[string]any{"properties": []any{
			map[string]any{"key": "due", "name": "Due", "type": "DATE"},
		}},
	}, admin, `"1"`)
	statusCode(t, resp, body, http.StatusOK)

	// The conversion leaves a default view; take its id.
	resp, body = h.do(t, http.MethodGet, "/collections/"+collID+"/views", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var srcViews struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &srcViews); err != nil {
		t.Fatal(err)
	}
	if len(srcViews.Items) != 1 || srcViews.Items[0].Name != "All" {
		t.Fatalf("source views = %+v", srcViews.Items)
	}
	srcViewID := srcViews.Items[0].ID

	// A hand-embedded view fence in the body must come back remapped.
	fence := "Rows below.\n\n```thicket-view\ncollection: " + collID + "\nview: " + srcViewID + "\n```\n"
	resp, body = h.do2(t, http.MethodPut, "/pages/"+collID, map[string]any{
		"title": "Projects", "contentMd": fence,
	}, admin, `"1"`)
	statusCode(t, resp, body, http.StatusOK)

	for _, title := range []string{"Wire the rack", "Label the patch panel"} {
		resp, body = h.do(t, http.MethodPost, "/collections/"+collID+"/rows",
			map[string]any{"title": title, "properties": map[string]any{"due": "2026-03-01"}}, admin)
		statusCode(t, resp, body, http.StatusCreated)
	}

	archive := exportSpace(t, h, admin, srcID)
	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})
	resp, body = h.importUpload(t, "export.zip", string(archive), map[string]string{
		"source": "THICKET", "spaceId": targetID,
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	importJob := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, importJob); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	// The imported page is a collection again, with its rows underneath.
	items := spaceTree(t, h, admin, targetID)
	if len(items) != 1 || items[0].Title != "Projects" || !items[0].IsCollection || !items[0].HasChildren {
		t.Fatalf("tree = %+v", items)
	}
	newID := items[0].ID

	// The schema and the view come back as they were exported.
	resp, body = h.do(t, http.MethodGet, "/collections/"+newID+"/schema", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"due"`) || !strings.Contains(string(body), `"DATE"`) {
		t.Errorf("imported schema = %s", body)
	}

	resp, body = h.do(t, http.MethodGet, "/collections/"+newID+"/views", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var views struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &views); err != nil {
		t.Fatal(err)
	}
	if len(views.Items) != 1 || views.Items[0].Name != "All" || views.Items[0].Type != "TABLE" {
		t.Fatalf("imported views = %+v", views.Items)
	}
	newViewID := views.Items[0].ID
	if newViewID == srcViewID {
		t.Error("the import kept the source view id")
	}

	// The rows query through the imported view.
	resp, body = h.do(t, http.MethodPost, "/collections/"+newID+"/query",
		map[string]any{"viewId": newViewID}, admin)
	statusCode(t, resp, body, http.StatusOK)
	for _, title := range []string{"Wire the rack", "Label the patch panel"} {
		if !strings.Contains(string(body), title) {
			t.Errorf("query result lacks %q: %s", title, body)
		}
	}
	if !strings.Contains(string(body), "2026-03-01") {
		t.Errorf("query result lacks the property value: %s", body)
	}

	// The hand-embedded thicket-view fence comes back remapped onto the
	// imported collection and view.
	imported := string(mustGetPage(t, h, admin, newID))
	if !strings.Contains(imported, "```thicket-view") ||
		!strings.Contains(imported, "collection: "+newID) ||
		!strings.Contains(imported, "view: "+newViewID) {
		t.Errorf("imported page lacks the remapped view block: %s", imported)
	}
	if strings.Contains(imported, "view: "+srcViewID) || strings.Contains(imported, "collection: "+collID) {
		t.Error("the old ids survived in the page body")
	}
}

// R7-F34: validation must not refuse a genuine export. Views are saved, then a
// property they use is removed or retyped; the export still imports as a
// collection with the same views. The board keeps its dead groupBy (Q-036).
func TestImportThicketZipCollectionAfterSchemaChange(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	type view struct {
		Name       string `json:"name"`
		Type       string `json:"type"`
		Definition any    `json:"definition"`
	}
	viewsOf := func(id string) []view {
		t.Helper()
		resp, body := h.do(t, http.MethodGet, "/collections/"+id+"/views", nil, admin)
		statusCode(t, resp, body, http.StatusOK)
		var doc struct {
			Items []view `json:"items"`
		}
		if err := json.Unmarshal(body, &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Items
	}

	const due = `{"key":"due","name":"Due","type":"DATE"}`
	for name, after := range map[string]string{
		"removed": `[` + due + `]`,
		"retyped": `[` + due + `,{"key":"status","name":"Status","type":"TEXT"}]`,
	} {
		srcID := createSpaceReq(t, h, admin, map[string]any{"name": "Source " + name})
		collID := newSpacePage(t, h, admin, srcID, "Projects", nil)
		resp, body := h.do(t, http.MethodPost, "/pages/"+collID+"/collection", nil, admin)
		statusCode(t, resp, body, http.StatusOK)
		putSchema := func(props, etag string) {
			t.Helper()
			resp, body := h.do2(t, http.MethodPut, "/collections/"+collID+"/schema",
				map[string]any{"schema": map[string]any{"properties": json.RawMessage(props)}}, admin, etag)
			statusCode(t, resp, body, http.StatusOK)
		}
		putSchema(`[`+due+`,{"key":"status","name":"Status","type":"STATUS","options":[{"value":"Todo","color":"GRAY"}]}]`, `"1"`)
		for _, v := range []view{
			{"Table", "TABLE", json.RawMessage(`{"filter":{"and":[{"property":"status","op":"EQ","value":"Todo"},{"property":"due","op":"GT","value":"TODAY"}]},` +
				`"sort":[{"property":"status","direction":"ASC"},{"property":"due","direction":"DESC"}],"groupBy":"status"}`)},
			{"Board", "BOARD", json.RawMessage(`{"groupBy":"status","board":{"columnOrder":["Todo"]}}`)},
		} {
			resp, body := h.do(t, http.MethodPost, "/collections/"+collID+"/views", v, admin)
			statusCode(t, resp, body, http.StatusCreated)
		}
		putSchema(after, `"2"`)

		targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target " + name})
		resp, body = h.importUpload(t, "export.zip", string(exportSpace(t, h, admin, srcID)), map[string]string{
			"source": "THICKET", "spaceId": targetID,
		}, admin)
		statusCode(t, resp, body, http.StatusAccepted)
		jobID := jsonField(t, body, "jobId")
		if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
			t.Fatalf("%s: import job status = %s", name, status)
		}
		if issues := importReport(t, h, admin, jobID).Issues; len(issues) != 0 {
			t.Errorf("%s: issues = %+v, want none", name, issues)
		}
		items := spaceTree(t, h, admin, targetID)
		if len(items) != 1 || !items[0].IsCollection {
			t.Errorf("%s: tree = %+v, want one collection", name, items)
			continue
		}
		if got, want := viewsOf(items[0].ID), viewsOf(collID); len(want) != 3 || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: imported views = %+v, want %+v", name, got, want)
		}
	}
}

// R7-F06 / MD§7.1: one bad page must not stop the import — invalid user
// front-matter is kept as text, an over-long title is cut and NUL bytes are
// removed; each bad file lands in the job's report.
func TestImportThicketZipBadPages(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})

	block := func(id string) []string {
		return []string{
			"thicket:",
			"  id: " + id,
			`  createdAt: "2026-12-01T10:00:00Z"`,
			`  updatedAt: "2026-12-01T11:30:00Z"`,
			"  order: 1",
		}
	}
	page := func(fmLines []string, body string) string {
		return "---\n" + strings.Join(fmLines, "\n") + "\n---\n\n" + body
	}

	goodID, badFMID, longID, nulID, escID := mustV7(t), mustV7(t), mustV7(t), mustV7(t), mustV7(t)
	longTitle := strings.Repeat("L", 600)
	nul := "\x00" // a real NUL byte
	coll := func(viewName, viewType, propName, propType string) string {
		return page(append(block(mustV7(t)),
			"  collection:",
			"    schema:",
			"      properties: [{key: p, name: "+propName+", type: "+propType+"}]",
			"    views:",
			"      - {id: "+mustV7(t)+", name: "+viewName+", type: "+viewType+", definition: {}}",
		), "Collection body.\n")
	}

	entries := [][2]string{
		{"Space/_space.yaml", "name: Space\n"},
		// Good page.
		{"Space/Good.md", page(append([]string{"tag: alpha"}, block(goodID)...), "The good body.\n")},
		// Invalid user front-matter: a list, not a mapping.
		{"Space/BadFM.md", page(append([]string{
			"- not a mapping at all",
		}, block(badFMID)...), "Body of the broken one.\n")},
		// Title over 500 runes.
		{"Space/LongTitle.md", page(append(block(longID), "  title: \""+longTitle+"\""), "Long body.\n")},
		// NUL bytes in title and body.
		{"Space/Nul.md", page(append(block(nulID), `  title: "N`+nul+`Title"`),
			"Body with "+nul+" a NUL.\n")},
		// A NUL written as a YAML escape: only the parsed value holds it.
		{"Space/EscNul.md", page(append([]string{`k: "a\0b"`}, block(escID)...), "Escaped NUL body.\n")},
		// Raw dirt does not hide a bad field: the title is still cleaned.
		{"Space/NulLong.md", page(append(block(mustV7(t)), "  title: "+longTitle), "a"+nul+"b\n")},
		{"Space/Utf8Long.md", page(append(block(mustV7(t)), "  title: "+longTitle), "caf\xe9\n")},
		{"Space/NulEscTitle.md", page(append(block(mustV7(t)), `  title: "Esc\0Title"`), "a"+nul+"b\n")},
		// A NUL escape inside the collection definition.
		{"Space/CollGood.md", coll("v", "TABLE", "n", "TEXT")},
		{"Space/CollView.md", coll(`"v\0"`, "TABLE", "n", "TEXT")},
		{"Space/CollProp.md", coll("v", "TABLE", `"n\0"`, "TEXT")},
		// R7-F34: a definition the API would refuse.
		{"Space/CollViewType.md", coll("v", "NOPE", "n", "TEXT")},
		{"Space/CollPropType.md", coll("v", "TABLE", "n", "NOPE")},
	}

	r, b := h.importUpload(t, "bad-pages.zip", buildZipBytes(t, entries), map[string]string{
		"source": "THICKET", "spaceId": targetID,
	}, admin)
	statusCode(t, r, b, http.StatusAccepted)
	jobID := jsonField(t, b, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	resp, body := h.do(t, http.MethodGet, "/jobs/"+jobID, nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var jobDoc struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(body, &jobDoc); err != nil {
		t.Fatalf("job body: %v (%s)", err, body)
	}
	var rep struct {
		Pages  int `json:"pages"`
		Issues []struct {
			File   string `json:"file"`
			Reason string `json:"reason"`
		} `json:"issues"`
	}
	if err := json.Unmarshal(jobDoc.Result, &rep); err != nil {
		t.Fatalf("result: %v (%s)", err, jobDoc.Result)
	}

	if rep.Pages != 13 {
		t.Errorf("pages imported = %d, want all thirteen (bad ones fixed or kept as text)", rep.Pages)
	}

	want := map[string]string{ // file -> substring of the reason it was listed for
		"Space/BadFM.md":     "invalid front-matter",
		"Space/LongTitle.md": "cleaned",
		"Space/Nul.md":       "cleaned",
		"Space/EscNul.md":    "invalid front-matter",

		"Space/NulLong.md":     "cleaned",
		"Space/Utf8Long.md":    "cleaned",
		"Space/NulEscTitle.md": "cleaned",
		"Space/CollView.md":    "invalid front-matter",
		"Space/CollProp.md":    "invalid front-matter",

		"Space/CollViewType.md": "invalid front-matter",
		"Space/CollPropType.md": "invalid front-matter",
	}
	got := map[string]string{}
	for _, is := range rep.Issues {
		got[is.File] = is.Reason
	}
	if len(got) != len(want) {
		t.Fatalf("issues = %v, want exactly %+v", got, want)
	}
	for file, sub := range want {
		if !strings.Contains(got[file], sub) {
			t.Errorf("issue for %s = %q, want it to contain %q", file, got[file], sub)
		}
	}

	// The over-long title was cut, not left to abort the insert.
	items := spaceTree(t, h, admin, targetID)
	if len(items) != 13 {
		t.Fatalf("target tree = %+v, want thirteen pages", items)
	}
	for _, it := range items {
		if len([]rune(it.Title)) > 500 {
			t.Errorf("title not truncated: %d runes", len([]rune(it.Title)))
		}
		if strings.ContainsRune(it.Title, '\x00') {
			t.Errorf("NUL survived in title: %q", it.Title)
		}
		if strings.Contains(it.Title, "LLL") && len([]rune(it.Title)) != 500 {
			t.Errorf("long title wrong length: %d", len([]rune(it.Title)))
		}
	}
	if !slices.ContainsFunc(items, func(i treeItem) bool { return i.Title == longTitle[:500] }) {
		t.Errorf("truncated title %q not in tree: %+v", longTitle[:500], items)
	}
	if !slices.ContainsFunc(items, func(i treeItem) bool { return i.Title == "EscTitle" }) {
		t.Errorf("title with an escaped NUL not cleaned: %+v", items)
	}

	// The good collection is one; a bad definition leaves a plain page.
	for _, it := range items {
		if strings.HasPrefix(it.Title, "Coll") && it.IsCollection != (it.Title == "CollGood") {
			t.Errorf("%s: isCollection = %v", it.Title, it.IsCollection)
		}
	}
}

// mustV7 builds a UUIDv7 for the hand-made archive.
func mustV7(t *testing.T) string {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id.String()
}

// R7-F07 / MD§7.1: page-link properties in a row's front-matter must be
// remapped onto the imported pages, not left pointing at source ids.
func TestImportThicketZipPageLinkProperties(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	srcID := createSpaceReq(t, h, admin, map[string]any{"name": "Source"})
	targetPageID := newSpacePage(t, h, admin, srcID, "Link Target", nil)
	collID := newSpacePage(t, h, admin, srcID, "Links", nil)

	resp, body := h.do(t, http.MethodPost, "/pages/"+collID+"/collection", nil, admin)
	statusCode(t, resp, body, http.StatusOK)

	resp, body = h.do2(t, http.MethodPut, "/collections/"+collID+"/schema", map[string]any{
		"schema": map[string]any{"properties": []any{
			map[string]any{"key": "related", "name": "Related", "type": "PAGE_LINK"},
		}},
	}, admin, `"1"`)
	statusCode(t, resp, body, http.StatusOK)

	resp, body = h.do(t, http.MethodPost, "/collections/"+collID+"/rows",
		map[string]any{
			"title":      "Row One",
			"properties": map[string]any{"related": "[[Link Target|" + targetPageID + "]]"},
		}, admin)
	statusCode(t, resp, body, http.StatusCreated)

	archive := exportSpace(t, h, admin, srcID)
	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})
	resp, body = h.importUpload(t, "export.zip", string(archive), map[string]string{
		"source": "THICKET", "spaceId": targetID,
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	importJob := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, importJob); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	var importedTargetID, importedCollID string
	for _, it := range spaceTree(t, h, admin, targetID) {
		switch it.Title {
		case "Link Target":
			importedTargetID = it.ID
		case "Links":
			importedCollID = it.ID
		}
	}
	if importedTargetID == "" || importedCollID == "" {
		t.Fatalf("imported tree lacks pages: target=%q coll=%q", importedTargetID, importedCollID)
	}

	resp, body = h.do(t, http.MethodGet, "/collections/"+importedCollID+"/views", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var views struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &views); err != nil {
		t.Fatal(err)
	}
	if len(views.Items) != 1 {
		t.Fatalf("imported views = %+v", views.Items)
	}

	resp, body = h.do(t, http.MethodPost, "/collections/"+importedCollID+"/query",
		map[string]any{"viewId": views.Items[0].ID}, admin)
	statusCode(t, resp, body, http.StatusOK)

	var query struct {
		PageLinks []struct {
			PageID string  `json:"pageId"`
			Title  *string `json:"title"`
		} `json:"pageLinks"`
	}
	if err := json.Unmarshal(body, &query); err != nil {
		t.Fatalf("query body: %v (%s)", err, body)
	}
	if len(query.PageLinks) != 1 {
		t.Fatalf("pageLinks = %+v, want exactly one", query.PageLinks)
	}
	if query.PageLinks[0].PageID != importedTargetID {
		t.Errorf("page-link property points at %q, want the imported page %q", query.PageLinks[0].PageID, importedTargetID)
	}
	if query.PageLinks[0].Title == nil || *query.PageLinks[0].Title != "Link Target" {
		t.Errorf("page-link title = %v, want Link Target", query.PageLinks[0].Title)
	}

	// The stored front-matter carries the new id, not the source one.
	kids := childTree(t, h, admin, targetID, importedCollID)
	if len(kids) != 1 || kids[0].Title != "Row One" {
		t.Fatalf("row page missing: %+v", kids)
	}
	rowPage := string(mustGetPage(t, h, admin, kids[0].ID))
	if !strings.Contains(rowPage, "[[Link Target|"+importedTargetID+"]]") {
		t.Errorf("row front-matter not remapped: %s", rowPage)
	}
	if strings.Contains(rowPage, targetPageID) {
		t.Errorf("source id survived in the row: %s", rowPage)
	}
}

// R7-F08 / MD§6, §7: a RELATIVE export carries standard Markdown links; the
// importer resolves them against the archive and restores [[Title|new id]],
// leaving external links alone.
func TestImportThicketZipRelativeLinks(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	srcID := createSpaceReq(t, h, admin, map[string]any{"name": "Source"})
	notesID := newSpacePage(t, h, admin, srcID, "Notes", nil)
	alphaID := newSpacePage(t, h, admin, srcID, "Alpha", map[string]any{"parentId": notesID})
	betaID := newSpacePage(t, h, admin, srcID, "Beta", nil)

	resp, body := h.do2(t, http.MethodPut, "/pages/"+alphaID, map[string]any{
		"title": "Alpha", "contentMd": "See [[Beta|" + betaID + "]] and [ext](https://example.com/page.md).\n",
	}, admin, `"1"`)
	statusCode(t, resp, body, http.StatusOK)

	// Export the space with RELATIVE link style.
	resp, body = h.do(t, http.MethodPost, "/exports", map[string]any{
		"scope": "SPACE", "spaceId": srcID, "format": "MARKDOWN_ZIP", "linkStyle": "RELATIVE",
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	exportJob := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, exportJob); status != "SUCCEEDED" {
		t.Fatalf("export job status = %s", status)
	}
	dlResp, archive := h.do(t, http.MethodGet, "/exports/"+exportJob+"/download", nil, admin)
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("download: %d", dlResp.StatusCode)
	}

	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	sawRelative := false
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(rc)
		_ = rc.Close()
		if strings.Contains(string(data), "[Beta](../Beta.md)") {
			sawRelative = true
		}
		if strings.Contains(string(data), "[[Beta|") {
			t.Fatalf("RELATIVE export still carries a wiki link in %s", f.Name)
		}
	}
	if !sawRelative {
		t.Fatal("the RELATIVE export carries no relative link to Beta")
	}

	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})
	resp, body = h.importUpload(t, "relative.zip", string(archive), map[string]string{
		"source": "THICKET", "spaceId": targetID,
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	importJob := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, importJob); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	var importedNotesID, importedBetaID string
	for _, it := range spaceTree(t, h, admin, targetID) {
		switch it.Title {
		case "Notes":
			importedNotesID = it.ID
		case "Beta":
			importedBetaID = it.ID
		}
	}
	if importedNotesID == "" || importedBetaID == "" {
		t.Fatalf("imported tree missing pages: notes=%q beta=%q", importedNotesID, importedBetaID)
	}

	kids := childTree(t, h, admin, targetID, importedNotesID)
	if len(kids) != 1 || kids[0].Title != "Alpha" {
		t.Fatalf("Notes children = %+v, want Alpha", kids)
	}
	imported := string(mustGetPage(t, h, admin, kids[0].ID))

	if !strings.Contains(imported, "[[Beta|"+importedBetaID+"]]") {
		t.Errorf("relative link not restored to a wiki link:\n%s", imported)
	}
	if strings.Contains(imported, "[Beta](../Beta.md)") {
		t.Errorf("relative link survived the import:\n%s", imported)
	}
	if !strings.Contains(imported, "[ext](https://example.com/page.md)") {
		t.Errorf("external link was touched:\n%s", imported)
	}
	if strings.Contains(imported, betaID) {
		t.Errorf("source id survived in the body:\n%s", imported)
	}
}

// R7-F09 / MD§6: "." and ".." are path segments, not names. The export uses
// "Untitled" for them; the real titles ride in _space.yaml and thicket.title,
// so a space ".." holding page ".." exports with no dot segments and imports
// again with both titles intact.
func TestImportThicketZipDotNames(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	srcID := createSpaceReq(t, h, admin, map[string]any{"name": ".."})
	dotPage := newSpacePage(t, h, admin, srcID, "..", nil)
	newSpacePage(t, h, admin, srcID, "Child", map[string]any{"parentId": dotPage})

	archive := exportSpace(t, h, admin, srcID)
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}

	sawSpaceMeta := false
	for _, f := range zr.File {
		for _, seg := range strings.Split(f.Name, "/") { // R7-F09: never a dot segment
			if seg == "." || seg == ".." {
				t.Fatalf("archive entry %q carries a dot path segment", f.Name)
			}
		}
		if !strings.HasSuffix(f.Name, "/_space.yaml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		meta, _ := io.ReadAll(rc)
		_ = rc.Close()
		sawSpaceMeta = true
		if !strings.Contains(string(meta), "name: ..") {
			t.Errorf("_space.yaml lost the real space name: %s", meta)
		}
	}
	if !sawSpaceMeta {
		t.Fatal("the archive has no _space.yaml inside a space folder")
	}

	// Re-import without a target: spaces are recreated from _space.yaml.
	resp, body := h.importUpload(t, "dots.zip", string(archive), map[string]string{
		"source": "THICKET",
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	importJob := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, importJob); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	resp, body = h.do(t, http.MethodGet, "/spaces", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var spaces struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &spaces); err != nil {
		t.Fatal(err)
	}
	var recreatedID string // the import's space, not srcID (deduped to ".. (2)")
	for _, sp := range spaces.Items {
		if sp.ID != srcID && strings.HasPrefix(sp.Name, "..") {
			recreatedID = sp.ID
		}
	}
	if recreatedID == "" {
		t.Fatalf("no space named .. was recreated: %+v", spaces.Items)
	}

	tree := spaceTree(t, h, admin, recreatedID)
	var dotPageImported string
	for _, it := range tree {
		if it.Title == ".." && it.HasChildren {
			dotPageImported = it.ID
		}
	}
	if dotPageImported == "" {
		t.Fatalf("recreated space lacks the page titled ..: %+v", tree)
	}

	kids := childTree(t, h, admin, recreatedID, dotPageImported)
	if len(kids) != 1 || kids[0].Title != "Child" {
		t.Fatalf("page .. children = %+v, want Child", kids)
	}

	// The real title rides in thicket.title inside the page file.
	resp, body = h.do(t, http.MethodGet, "/pages/"+dotPageImported, nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"title":".."`) {
		t.Errorf("imported page title is not ..: %s", body)
	}
}

// R7-F11 / MD§7.1: recreated spaces live inside the import transaction —
// when the write fails later on, none of them stay behind. The failure is a
// server error, attachment storage that cannot be written: no bad page may
// fail the write (R7-F06, R7-F33).
func TestImportThicketZipFailedWriteLeavesNoSpace(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	block := func(id string, order int) []string {
		return []string{
			"thicket:",
			"  id: " + id,
			`  createdAt: "2026-12-01T10:00:00Z"`,
			`  updatedAt: "2026-12-01T11:30:00Z"`,
			fmt.Sprintf("  order: %d", order),
		}
	}
	page := func(fmLines []string, body string) string {
		return "---\n" + strings.Join(fmLines, "\n") + "\n---\n\n" + body
	}

	// A regular file where the blob directory belongs fails the upload.
	if err := os.WriteFile(h.dataDir+"/files/sha256", []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	attachment := "_attachments/" + mustV7(t) + "-note.txt"
	entries := [][2]string{
		{"Export/Space/_space.yaml", "name: Failing Space\n"},
		{"Export/Space/Good.md", page(block(mustV7(t), 1), "The good body.\n")},
		{"Export/Space/Attached.md", page(block(mustV7(t), 2), "[note](../"+attachment+")\n")},
		{"Export/" + attachment, "A note.\n"},
	}

	resp, body := h.importUpload(t, "fail-space.zip", buildZipBytes(t, entries), map[string]string{
		"source": "THICKET", // no spaceId: the spaces are recreated from _space.yaml
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "FAILED" {
		t.Fatalf("import job status = %s, want FAILED", status)
	}

	resp, body = h.do(t, http.MethodGet, "/spaces", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var spaces struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &spaces); err != nil {
		t.Fatal(err)
	}
	for _, sp := range spaces.Items { // R7-F11: nothing committed outside the failed tx
		if strings.HasPrefix(sp.Name, "Failing Space") {
			t.Fatalf("failed import left space %q (id %s) behind", sp.Name, sp.ID)
		}
	}
}

// R7-F12: the job row and its staged file commit together. When staging fails
// here (the imports root is a regular file), the rollback must leave no job.
func TestImportUploadStagingFailureLeavesNoJob(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	// Turn <dataDir>/imports into a regular file so MkdirAll inside
	// stageImport fails.
	if err := os.WriteFile(h.dataDir+"/imports", []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}

	r, body := h.importUpload(t, "staged.zip", buildZipBytes(t, [][2]string{
		{"Space/_space.yaml", "name: Space\n"},
	}), map[string]string{"source": "THICKET"}, admin)
	if r.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", r.StatusCode, body)
	}

	rows, err := h.q.ListJobsByKind(context.Background(), ref.JobKindImport) // R7-F12: the rolled-back row must not exist
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range rows {
		t.Fatalf("failed staging left IMPORT job %s (status %v) behind", pgutil.FromUUID(j.ID), j.JobStatusKey)
	}

	if fi, err := os.Stat(h.dataDir + "/imports"); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("imports root is no longer the regular file: %v / %v", fi, err)
	}
}

// R7-F28: the upload streams to disk; a successful request renames it into
// <jobId>/upload.zip (no .staging-* left behind), and a refused request
// removes it.
func TestImportUploadStagesWithoutLeftovers(t *testing.T) {
	h := newExportHarnessWith(t, exportOpts{maxImport: 8 << 20})
	admin := newJar()
	runSetup(t, h, admin)

	spaceID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})
	resp, body := h.importUpload(t, "ok.zip", buildZipBytes(t, [][2]string{
		{"Space/_space.yaml", "name: Space\n"},
	}), map[string]string{"source": "THICKET", "spaceId": spaceID}, admin)
	statusCode(t, resp, body, http.StatusAccepted)

	root := h.dataDir + "/imports"
	readRoot := func() []os.DirEntry {
		t.Helper()
		list, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}

	for _, e := range readRoot() {
		if strings.HasPrefix(e.Name(), ".staging-") {
			t.Fatalf("leftover staged file %q after a successful upload", e.Name())
		}
		if !e.IsDir() {
			t.Fatalf("unexpected entry %q in the imports root", e.Name())
		}
		if _, err := os.Stat(root + "/" + e.Name() + "/upload.zip"); err != nil {
			t.Fatalf("no upload.zip in %q: %v", e.Name(), err)
		}
	}

	// A refused upload (non-admin recreating spaces) must clean up too.
	setSignupMode(t, h, "OPEN")
	plain := newJar()
	if resp2, body := h.do(t, http.MethodPost, "/auth/signup", signupBody("plain"), plain); resp2.StatusCode >= 400 {
		t.Fatalf("signup: %d %s", resp2.StatusCode, body)
	}
	resp, _ = h.importUpload(t, "refused.zip", buildZipBytes(t, [][2]string{
		{"Space/_space.yaml", "name: Space\n"},
	}), map[string]string{"source": "THICKET"}, plain)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	for _, e := range readRoot() { // nothing may have survived the refusal
		if strings.HasPrefix(e.Name(), ".staging-") || !e.IsDir() {
			t.Fatalf("leftover entry %q after a refused upload", e.Name())
		}
	}
}

// R7-F14 / MD§6, §7.1: a space folder with no pages still carries its
// _space.yaml — an all-empty workspace imports, and an empty space survives
// the export → import round trip.
func TestImportThicketZipEmptySpaces(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	// 1. Only empty spaces: two folders holding nothing but _space.yaml used
	// to fail with "the archive has no space folders".
	resp, body := h.importUpload(t, "empty.zip", buildZipBytes(t, [][2]string{
		{"Alpha/_space.yaml", "name: Alpha\n"},
		{"Beta/_space.yaml", "name: Beta\n"},
	}), map[string]string{"source": "THICKET"}, admin) // no target: spaces are recreated
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("all-empty import failed: %s", status)
	}

	resp, body = h.do(t, http.MethodGet, "/jobs/"+jobID, nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var jobDoc struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(body, &jobDoc); err != nil {
		t.Fatalf("job body: %v (%s)", err, body)
	}
	var rep struct {
		Pages  int      `json:"pages"`
		Spaces []string `json:"spaces"`
	}
	if err := json.Unmarshal(jobDoc.Result, &rep); err != nil {
		t.Fatalf("result: %v (%s)", err, jobDoc.Result)
	}
	if rep.Pages != 0 || len(rep.Spaces) != 2 { // both spaces, zero pages
		t.Fatalf("report = %+v, want two empty spaces", rep)
	}

	resp, body = h.do(t, http.MethodGet, "/spaces", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var spaces struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &spaces); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Alpha", "Beta"} { // R7-F14: both survive
		found := false
		for _, sp := range spaces.Items {
			if sp.Name == want {
				found = true
			}
		}
		if !found {
			t.Errorf("recreated space %q missing: %+v", want, spaces.Items)
		}
	}

	// 2. Round trip: an empty space exports its _space.yaml alone and comes
	// back as a (deduped) empty space.
	lonelyID := createSpaceReq(t, h, admin, map[string]any{"name": "Lonely"})
	archive := exportSpace(t, h, admin, lonelyID)

	resp, body = h.importUpload(t, "lonely.zip", string(archive), map[string]string{
		"source": "THICKET",
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID = jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("empty-space round trip failed: %s", status)
	}

	resp, body = h.do(t, http.MethodGet, "/spaces", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	if err := json.Unmarshal(body, &spaces); err != nil {
		t.Fatal(err)
	}
	var recreatedID string
	for _, sp := range spaces.Items { // "Lonely (2)" — the source still holds the name
		if strings.HasPrefix(sp.Name, "Lonely") && sp.ID != lonelyID {
			recreatedID = sp.ID
		}
	}
	if recreatedID == "" {
		t.Fatalf("the empty space did not survive the round trip: %+v", spaces.Items)
	}
	if tree := spaceTree(t, h, admin, recreatedID); len(tree) != 0 {
		t.Errorf("recreated empty space has pages: %+v", tree)
	}
}

// R7-F15 / API§2.10: the report carries both link outcomes — page links
// rewritten to pages of this import (resolved) and every other page link,
// left as it is (unresolved). One archive with one of each.
func TestImportThicketZipLinkCounts(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	pageAID := mustV7(t)
	pageBID := mustV7(t)
	ghostID := "01234567-89ab-4cde-8f01-23456789abcd" // a canonical uuid the archive lacks

	block := func(id string, order int) []string {
		return []string{
			"thicket:",
			"  id: " + id,
			`  createdAt: "2026-12-01T10:00:00Z"`,
			`  updatedAt: "2026-12-01T11:30:00Z"`,
			fmt.Sprintf("  order: %d", order),
		}
	}
	page := func(fmLines []string, body string) string {
		return "---\n" + strings.Join(fmLines, "\n") + "\n---\n\n" + body
	}

	resp, body := h.importUpload(t, "links.zip", buildZipBytes(t, [][2]string{
		{"Space/_space.yaml", "name: Link Space\n"},
		{"Space/A.md", page(block(pageAID, 1), "To [[B|"+pageBID+"]], to [[Ghost|"+ghostID+"]] and bare [[Nobody]].\n")},
		{"Space/B.md", page(block(pageBID, 2), "The other one.\n")},
	}), map[string]string{"source": "THICKET"}, admin) // no target: spaces are recreated
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	resp, body = h.do(t, http.MethodGet, "/jobs/"+jobID, nil, admin)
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
	if rep.Pages != 2 { // R7-F15: the pages land, and both link kinds are reported
		t.Fatalf("pages = %d, want 2", rep.Pages)
	}
	if rep.LinksResolved != 1 || rep.LinksUnresolved != 2 { // [[B|…]] / [[Ghost|…]], bare [[Nobody]]
		t.Fatalf("links = %d resolved / %d unresolved, want 1 / 2", rep.LinksResolved, rep.LinksUnresolved)
	}

	// The resolved link points at the imported page now.
	resp, body = h.do(t, http.MethodGet, "/spaces", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	var spaces struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &spaces); err != nil {
		t.Fatal(err)
	}
	var spaceID string // the recreated one; setup may hold others
	for _, sp := range spaces.Items {
		if strings.HasPrefix(sp.Name, "Link Space") {
			spaceID = sp.ID
		}
	}
	if spaceID == "" {
		t.Fatalf("recreated space missing: %+v", spaces.Items)
	}
	tree := spaceTree(t, h, admin, spaceID)
	if len(tree) != 2 {
		t.Fatalf("tree = %+v", tree)
	}
	var aBody string
	for _, item := range tree { // page A, regardless of sort order
		if body := string(mustGetPage(t, h, admin, item.ID)); strings.Contains(body, "[[Ghost|") {
			aBody = body
		}
	}
	if !strings.Contains(aBody, "[[B|") || strings.Count(aBody, "|"+ghostID+"]") != 1 {
		t.Errorf("link rewrite in A wrong: %s", aBody)
	}
	if !strings.Contains(aBody, "[[Nobody]]") { // the bare link stays exactly as written
		t.Errorf("bare link lost: %s", aBody)
	}
}

// R7-F36: a listed file whose ZIP entry name carries a NUL byte must not
// strand the job: the page imports with its fields cleaned, the report lists
// the file with the NUL removed, and the result — stored in jsonb, which
// refuses a NUL — saves.
func TestImportThicketZipNulEntryName(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	targetID := createSpaceReq(t, h, admin, map[string]any{"name": "Target"})

	pageID, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	pageFile, err := transfer.RenderPageFile(transfer.PageFile{
		ID:        pageID.String(),
		Title:     "Dirty Page",
		CreatedAt: now,
		UpdatedAt: now,
		Order:     1,
		FileName:  "Dirty Page",
		ContentMd: "dirty \x00 content\n", // NUL in the entry name and the content
	})
	if err != nil {
		t.Fatal(err)
	}
	spaceYAML, err := transfer.RenderSpaceYAML("Nul Space", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range [][2]string{
		{"export/Nul Space/_space.yaml", spaceYAML},
		{"export/Nul Space/Dirt\x00y.md", pageFile},
	} {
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

	resp, body := h.importUpload(t, "nul.zip", buf.String(), map[string]string{
		"source": "THICKET", "spaceId": targetID,
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("import job status = %s", status)
	}

	// The job result is stored and readable: the listed file is there with
	// its NUL removed, and the page imported under its cleaned entry name.
	rep := importReport(t, h, admin, jobID)
	if len(rep.Issues) != 1 || rep.Issues[0].File != "export/Nul Space/Dirty.md" {
		t.Errorf("issues = %+v, want the cleaned file name listed", rep.Issues)
	}
	tree := spaceTree(t, h, admin, targetID)
	if len(tree) != 1 || tree[0].Title != "Dirty" {
		t.Fatalf("tree = %+v", tree)
	}
}
