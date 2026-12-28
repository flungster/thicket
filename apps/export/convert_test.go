package main

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stubPandoc installs an executable named "pandoc" at the front of PATH
// that writes the script's behaviour into the output file: it either fails
// or copies its input into a "PDF".
func stubPandoc(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	stub := filepath.Join(dir, "pandoc")
	body := "#!/bin/sh\n" + script + "\n"
	if err := os.WriteFile(stub, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

// convertBody packs the markdown and the assets into a multipart body.
func convertBody(t *testing.T, markdown string, assets map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("markdown", "input.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte(markdown)); err != nil {
		t.Fatal(err)
	}
	for name, content := range assets {
		part, err := mw.CreateFormFile("asset", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, mw.FormDataContentType()
}

func post(t *testing.T, h *convertHandler, query, contentType string, body io.Reader) *http.Response {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/convert"+query, body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Result()
}

func TestConvertHappyPath(t *testing.T) {
	stubPandoc(t, `out=""; while [ $# -gt 0 ]; do if [ "$1" = "--out" ]; then out="$2"; shift 2; else shift; fi; done; printf '%%PDF-1.7 stub' > "$out"`)
	h := &convertHandler{timeout: 10 * time.Second}

	body, contentType := post0(t)
	resp := post(t, h, "?to=pdf", contentType, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/pdf" {
		t.Errorf("content type = %q", ct)
	}
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(buf.String(), "%PDF-1.7") {
		t.Errorf("body = %q", buf.String())
	}
}

func post0(t *testing.T) (*bytes.Buffer, string) {
	t.Helper()
	body, contentType := convertBody(t, "# Heading\n\n![img](pic.png)\n", map[string]string{"pic.png": "bytes"})
	return body, contentType
}

func TestConvertOnlyPDF(t *testing.T) {
	h := &convertHandler{timeout: time.Second}
	body, contentType := post0(t)
	resp := post(t, h, "?to=docx", contentType, body)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestConvertRejectsNonMultipart(t *testing.T) {
	h := &convertHandler{timeout: time.Second}
	resp := post(t, h, "?to=pdf", "application/json", strings.NewReader("{}"))
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("status = %d, want 415", resp.StatusCode)
	}
}

func TestConvertRequiresMarkdownPart(t *testing.T) {
	h := &convertHandler{timeout: time.Second}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("asset", "pic.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	resp := post(t, h, "?to=pdf", mw.FormDataContentType(), &body)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestConvertPandocFailure(t *testing.T) {
	stubPandoc(t, `echo "pandoc: something broke" >&2; exit 3`)
	h := &convertHandler{timeout: 10 * time.Second}
	body, contentType := post0(t)
	resp := post(t, h, "?to=pdf", contentType, body)
	if resp.StatusCode != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", resp.StatusCode)
	}
}

func TestConvertTimeout(t *testing.T) {
	stubPandoc(t, `exec sleep 30`)
	h := &convertHandler{timeout: 300 * time.Millisecond}
	body, contentType := post0(t)
	resp := post(t, h, "?to=pdf", contentType, body)
	if resp.StatusCode != http.StatusGatewayTimeout {
		t.Errorf("status = %d, want 504", resp.StatusCode)
	}
}

func TestConvertMissingPandoc(t *testing.T) {
	// An empty PATH: pandoc cannot run at all.
	t.Setenv("PATH", t.TempDir())
	h := &convertHandler{timeout: time.Second}
	body, contentType := post0(t)
	resp := post(t, h, "?to=pdf", contentType, body)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", resp.StatusCode)
	}
}

func TestConvertStagesAssetsRelatively(t *testing.T) {
	// The stub records the working directory's files; the markdown part and
	// the asset must both sit there for pandoc's relative reference.
	marker := filepath.Join(t.TempDir(), "args.txt")
	stubPandoc(t, fmt.Sprintf(`out=""; while [ $# -gt 0 ]; do if [ "$1" = "--out" ]; then out="$2"; shift 2; else shift; fi; done; printf 'x' > "$out"; ls > %q`, marker))
	h := &convertHandler{timeout: 10 * time.Second}
	body, contentType := convertBody(t, "![img](pic.png)\n", map[string]string{"pic.png": "bytes"})
	resp := post(t, h, "?to=pdf", contentType, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	listing := string(data)
	for _, want := range []string{"document.md", "pic.png", "document.pdf"} {
		if !strings.Contains(listing, want) {
			t.Errorf("staged dir lacks %s: %s", want, listing)
		}
	}
}

func TestEnvTimeout(t *testing.T) {
	t.Setenv("THICKET_EXPORT_TIMEOUT_SECONDS", "")
	if d, err := envTimeout(); err != nil || d != 120*time.Second {
		t.Errorf("default = %v, %v", d, err)
	}
	t.Setenv("THICKET_EXPORT_TIMEOUT_SECONDS", "5")
	if d, err := envTimeout(); err != nil || d != 5*time.Second {
		t.Errorf("5 = %v, %v", d, err)
	}
	t.Setenv("THICKET_EXPORT_TIMEOUT_SECONDS", "0")
	if _, err := envTimeout(); err == nil {
		t.Error("0 accepted")
	}
}
