//go:build integration

package api_test

// The PDF export against a stub sidecar (M6-T03, API§2.10): PDF joins the
// formats list only when THICKET_EXPORT_URL is set and the sidecar is
// healthy, the EXPORT job posts the converted Markdown to the sidecar and
// the download answers with its PDF.

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const stubPDF = "%PDF-1.7 stub pdf\n"

// stubSidecar is the export sidecar's contract: GET /healthz answers ok and
// POST /convert?to=pdf answers a PDF. It records what it received.
type stubSidecar struct {
	*httptest.Server
	markdown    string
	conversions int
}

func newStubSidecar(t *testing.T) *stubSidecar {
	t.Helper()
	s := &stubSidecar{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/healthz":
			_, _ = w.Write([]byte("ok"))
		case r.URL.Path == "/convert" && r.URL.Query().Get("to") == "pdf" && r.Method == http.MethodPost:
			body, err := io.ReadAll(r.Body)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			s.markdown = string(body)
			s.conversions++
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte(stubPDF))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// The end to end: a PAGE export in the PDF format runs the job, the job
// calls the sidecar with the converted page and the download answers its PDF.
func TestPDFExportEndToEnd(t *testing.T) {
	sidecar := newStubSidecar(t)
	h := newExportHarness(t, sidecar.URL)
	admin := newJar()
	runSetup(t, h, admin)

	spaceID := createSpaceReq(t, h, admin, map[string]any{"name": "Homelab"})
	pageID := newTestPage(t, h, admin, spaceID, "Getting Started")

	// The formats list carries PDF while the sidecar is healthy.
	resp, body := h.do(t, http.MethodGet, "/exports/formats", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	if !strings.Contains(string(body), `"PDF"`) {
		t.Fatalf("formats lack PDF: %s", body)
	}

	resp, body = h.do(t, http.MethodPost, "/exports", map[string]any{
		"scope": "PAGE", "pageId": pageID, "format": "PDF",
	}, admin)
	statusCode(t, resp, body, http.StatusAccepted)
	jobID := jsonField(t, body, "jobId")
	if status := waitForJob(t, h, admin, jobID); status != "SUCCEEDED" {
		t.Fatalf("job status = %s", status)
	}

	dlResp, dlBody := h.do(t, http.MethodGet, "/exports/"+jobID+"/download", nil, admin)
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("download: %d %s", dlResp.StatusCode, dlBody)
	}
	if got := dlResp.Header.Get("Content-Type"); got != "application/pdf" {
		t.Errorf("Content-Type = %q, want application/pdf", got)
	}
	if string(dlBody) != stubPDF {
		t.Errorf("downloaded %q, want the sidecar's PDF", dlBody)
	}
	if sidecar.conversions != 1 {
		t.Fatalf("sidecar conversions = %d, want 1", sidecar.conversions)
	}
	if !strings.Contains(sidecar.markdown, "name=\"markdown\"") {
		t.Errorf("the sidecar got no markdown part: %s", sidecar.markdown)
	}
	if !strings.Contains(sidecar.markdown, "Getting Started") {
		t.Errorf("the sidecar got no page title: %s", sidecar.markdown)
	}
}

// Without a configured sidecar PDF is not offered and not accepted; with a
// dead one the formats list leaves it out (API§2.10).
func TestPDFOnlyWithHealthySidecar(t *testing.T) {
	h := newExportHarness(t)
	admin := newJar()
	runSetup(t, h, admin)

	spaceID := createSpaceReq(t, h, admin, map[string]any{"name": "Homelab"})
	pageID := newTestPage(t, h, admin, spaceID, "Getting Started")

	resp, body := h.do(t, http.MethodGet, "/exports/formats", nil, admin)
	statusCode(t, resp, body, http.StatusOK)
	if strings.Contains(string(body), `"PDF"`) {
		t.Fatalf("formats carry PDF without a sidecar: %s", body)
	}
	resp, _ = h.do(t, http.MethodPost, "/exports", map[string]any{
		"scope": "PAGE", "pageId": pageID, "format": "PDF",
	}, admin)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("PDF without a sidecar: status %d, want 400", resp.StatusCode)
	}

	// A configured but dead sidecar: no PDF in the list, and a scope other
	// than PAGE stays a 400 even with the sidecar alive.
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	h2 := newExportHarness(t, deadURL)
	admin2 := newJar()
	runSetup(t, h2, admin2)
	spaceID2 := createSpaceReq(t, h2, admin2, map[string]any{"name": "Homelab"})
	pageID2 := newTestPage(t, h2, admin2, spaceID2, "Getting Started")

	resp, body = h2.do(t, http.MethodGet, "/exports/formats", nil, admin2)
	statusCode(t, resp, body, http.StatusOK)
	if strings.Contains(string(body), `"PDF"`) {
		t.Fatalf("formats carry PDF with a dead sidecar: %s", body)
	}
	resp, _ = h2.do(t, http.MethodPost, "/exports", map[string]any{
		"scope": "PAGE_TREE", "pageId": pageID2, "format": "PDF",
	}, admin2)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("PDF outside PAGE scope: status %d, want 400", resp.StatusCode)
	}
}
