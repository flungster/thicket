package transfer

import (
	"bytes"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/httpx"
)

// importForm builds a multipart body from name/value pairs; the part named
// "file" gets a file name.
func importForm(t *testing.T, pairs ...string) (body []byte, boundary string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for i := 0; i < len(pairs); i += 2 {
		var part io.Writer
		var err error
		if pairs[i] == "file" {
			part, err = w.CreateFormFile("file", "backup.zip")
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

// statusOf pulls the HTTP status out of a ready-to-return error.
func statusOf(t *testing.T, err error) int {
	t.Helper()
	var se *httpx.StatusError
	if !errors.As(err, &se) {
		t.Fatalf("err = %v, want a StatusError", err)
	}
	return se.Status
}

// R7-F28: the file part streams to dest byte for byte and never stays in
// memory; only the named text fields are kept, trimmed. The first part of a
// name wins and unknown parts are skipped (ReadParts semantics).
func TestStreamImportParts(t *testing.T) {
	body, boundary := importForm(t, "source", " THICKET ", "spaceId", " abc ", "other", strings.Repeat("x", 100),
		"file", "zip-bytes", "file", "later")

	var got bytes.Buffer
	fields, err := streamImportParts(multipart.NewReader(bytes.NewReader(body), boundary), &got, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != "zip-bytes" {
		t.Errorf("streamed file = %q, want zip-bytes", got.String())
	}
	if fields["source"] != "THICKET" || fields["spaceId"] != "abc" {
		t.Errorf("fields = %v, want the trimmed text fields", fields)
	}
	if _, ok := fields["other"]; ok || len(fields) != 2 {
		t.Errorf("fields = %v, want only source and spaceId", fields)
	}
}

func TestStreamImportPartsCaps(t *testing.T) {
	var got bytes.Buffer

	// One byte over the file cap: 413, like ReadParts.
	body, boundary := importForm(t, "file", strings.Repeat("z", 6))
	if _, err := streamImportParts(multipart.NewReader(bytes.NewReader(body), boundary), &got, 5); statusOf(t, err) != http.StatusRequestEntityTooLarge {
		t.Errorf("file over cap: %v", err)
	}

	// One byte over the text-field cap: 413.
	body, boundary = importForm(t, "source", strings.Repeat("s", httpx.MaxTextPart+1))
	if _, err := streamImportParts(multipart.NewReader(bytes.NewReader(body), boundary), &got, 1024); statusOf(t, err) != http.StatusRequestEntityTooLarge {
		t.Errorf("text field over cap: %v", err)
	}

	// No file part at all: 400 with the field named.
	body, boundary = importForm(t, "source", "THICKET")
	var se *httpx.StatusError
	if _, err := streamImportParts(multipart.NewReader(bytes.NewReader(body), boundary), &got, 1024); !errors.As(err, &se) || se.Status != http.StatusBadRequest {
		t.Errorf("missing file: %v", err)
	} else if se.Details["fields"].(map[string]string)["file"] != "is required" {
		t.Errorf("missing file details: %v", se.Details)
	}

	// Cut off inside a part: 400 malformed.
	cut := "--zz\r\nContent-Disposition: form-data; name=\"file\"\r\n\r\n12"
	if _, err := streamImportParts(multipart.NewReader(strings.NewReader(cut), "zz"), &got, 5); statusOf(t, err) != http.StatusBadRequest {
		t.Errorf("cut off inside a part: %v", err)
	}
}
