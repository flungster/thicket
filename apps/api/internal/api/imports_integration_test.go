//go:build integration

package api_test

// The Thicket ZIP import end to end (MD§7): a space export imported into a
// chosen target space and into spaces recreated from the archive, with the
// link remap, the restored timestamps and the " (2)" clash suffix.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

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
	ID          string `json:"id"`
	Title       string `json:"title"`
	HasChildren bool   `json:"hasChildren"`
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
