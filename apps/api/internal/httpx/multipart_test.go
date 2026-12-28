package httpx

import (
	"bytes"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// form builds a multipart body from name, value pairs; the part named "file"
// gets a file name.
func form(t *testing.T, pairs ...string) (body []byte, boundary string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for i := 0; i < len(pairs); i += 2 {
		var part io.Writer
		var err error
		if pairs[i] == "file" {
			part, err = w.CreateFormFile("file", "data.csv")
		} else {
			part, err = w.CreateFormField(pairs[i])
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, pairs[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), w.Boundary()
}

func TestReadParts(t *testing.T) {
	limits := map[string]int64{"file": 5, "pageId": MaxTextPart}
	body, boundary := form(t, "other", strings.Repeat("x", 100), "pageId", " 7 ", "file", "12345", "file", "later")
	parts, err := ReadParts(multipart.NewReader(bytes.NewReader(body), boundary), limits)
	if err != nil {
		t.Fatal(err)
	}
	if got := parts["file"]; string(got.Data) != "12345" || got.FileName != "data.csv" {
		t.Errorf("file = %q %q, want the first one", got.FileName, got.Data)
	}
	if got := parts["pageId"].Text(); got != "7" {
		t.Errorf("pageId = %q", got)
	}
	if _, ok := parts["other"]; ok || len(parts) != 2 {
		t.Errorf("parts = %v, want only the named ones", parts)
	}
}

func TestReadPartsErrors(t *testing.T) {
	limits := map[string]int64{"file": 5}
	status := func(t *testing.T, err error) int {
		t.Helper()
		var se *StatusError
		if !errors.As(err, &se) {
			t.Fatalf("err = %v, want a StatusError", err)
		}
		return se.Status
	}

	body, boundary := form(t, "file", "123456")
	if _, err := ReadParts(multipart.NewReader(bytes.NewReader(body), boundary), limits); status(t, err) != http.StatusRequestEntityTooLarge {
		t.Errorf("one byte over the part's limit: %v", err)
	}

	// The router's cap can end the body inside a part that is not even wanted.
	body, boundary = form(t, "other", strings.Repeat("x", 9000))
	capped := http.MaxBytesReader(httptest.NewRecorder(), io.NopCloser(bytes.NewReader(body)), 5000)
	if _, err := ReadParts(multipart.NewReader(capped, boundary), limits); status(t, err) != http.StatusRequestEntityTooLarge {
		t.Errorf("over the body cap: %v", err)
	}

	cut := "--zz\r\nContent-Disposition: form-data; name=\"file\"\r\n\r\n12"
	if _, err := ReadParts(multipart.NewReader(strings.NewReader(cut), "zz"), limits); status(t, err) != http.StatusBadRequest {
		t.Errorf("cut off inside a part: %v", err)
	}
}
