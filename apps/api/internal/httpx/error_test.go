package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteErrorEnvelope(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, http.StatusConflict, CodeVersionConflict, "The page was changed by someone else.",
		map[string]any{"currentVersion": 7})

	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content-type = %q", ct)
	}
	var body ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != CodeVersionConflict {
		t.Errorf("code = %q", body.Error.Code)
	}
	if body.Error.Details["currentVersion"] != float64(7) {
		t.Errorf("details = %v", body.Error.Details)
	}
}

func TestWriteErrorOmitsEmptyDetails(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteNotFound(rec)
	if !strings.Contains(rec.Body.String(), `"code":"NOT_FOUND"`) {
		t.Errorf("body = %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "details") {
		t.Errorf("empty details should be omitted: %s", rec.Body.String())
	}
}

func TestWriteValidationFailed(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteValidationFailed(rec, map[string]string{"title": "required"})
	var body ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest || body.Error.Code != CodeValidationFailed {
		t.Errorf("status=%d code=%q", rec.Code, body.Error.Code)
	}
	fields, ok := body.Error.Details["fields"].(map[string]any)
	if !ok || fields["title"] != "required" {
		t.Errorf("details.fields = %v", body.Error.Details)
	}
}
