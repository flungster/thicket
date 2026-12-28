package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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

func TestWriteFromErrorStatusError(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteFromError(rec, httptest.NewRequest(http.MethodGet, "/x", nil), &StatusError{
		Status:  http.StatusTooManyRequests,
		Code:    CodeRateLimited,
		Message: "Too many attempts. Try again later.",
		Headers: http.Header{"Retry-After": []string{"60"}},
	})
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got != "60" {
		t.Errorf("retry-after = %q", got)
	}
	var body ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != CodeRateLimited || body.Error.Message != "Too many attempts. Try again later." {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestWriteFromErrorUnwraps(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteFromError(rec, httptest.NewRequest(http.MethodGet, "/x", nil), fmt.Errorf("wrapped: %w", ErrNotFound))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"code":"NOT_FOUND"`) {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestWriteFromErrorUnknownIsInternal(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteFromError(rec, httptest.NewRequest(http.MethodGet, "/x", nil), errors.New("boom"))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"code":"INTERNAL"`) ||
		strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("body = %s", rec.Body.String())
	}
}

// The cause of a 500 goes to the log with the request id (api.md §1.2).
func TestWriteFromErrorLogsCause(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	r := httptest.NewRequest(http.MethodGet, "/pages/1", nil)
	r = r.WithContext(WithRequestID(r.Context(), "req-42"))
	WriteFromError(httptest.NewRecorder(), r, errors.New("disk on fire"))
	for _, want := range []string{"level=ERROR", "disk on fire", "request_id=req-42", "path=/pages/1"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log %q lacks %q", buf.String(), want)
		}
	}

	buf.Reset()
	WriteFromError(httptest.NewRecorder(), r, ErrNotFound)
	if buf.Len() != 0 {
		t.Errorf("a client error was logged: %q", buf.String())
	}
}

func TestValidationErrorEnvelope(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteFromError(rec, httptest.NewRequest(http.MethodGet, "/x", nil), ValidationError(map[string]string{"pageId": "must be a uuid"}))
	var body ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest || body.Error.Code != CodeValidationFailed {
		t.Errorf("status=%d code=%q", rec.Code, body.Error.Code)
	}
	fields, ok := body.Error.Details["fields"].(map[string]any)
	if !ok || fields["pageId"] != "must be a uuid" {
		t.Errorf("details.fields = %v", body.Error.Details)
	}
}

func TestWriteRequestError(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteRequestError(rec, errors.New("can't decode JSON body: boom"))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d", rec.Code)
	}
	var body ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != CodeValidationFailed || strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestSetupGateDone(t *testing.T) {
	for _, tc := range []struct {
		name string
		gate *SetupGate
		want bool
	}{
		{"before setup", NewSetupGate(func() (bool, error) { return false, nil }), false},
		{"after setup", NewSetupGate(func() (bool, error) { return true, nil }), true},
		{"the check fails", NewSetupGate(func() (bool, error) { return true, errors.New("db down") }), false},
		{"no gate", nil, true},
	} {
		if got := tc.gate.Done(); got != tc.want {
			t.Errorf("%s: Done = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRequestContext(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	if RequestFrom(r.Context()) != nil {
		t.Error("empty ctx should report no request")
	}
	ctx := WithRequest(r.Context(), r)
	if got := RequestFrom(ctx); got != r {
		t.Errorf("RequestFrom = %v, want the stored request", got)
	}
}
