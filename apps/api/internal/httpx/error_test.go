package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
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
	WriteFromError(rec, &StatusError{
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
	WriteFromError(rec, fmt.Errorf("wrapped: %w", ErrNotFound))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"code":"NOT_FOUND"`) {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestWriteFromErrorUnknownIsInternal(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteFromError(rec, errors.New("boom"))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"code":"INTERNAL"`) ||
		strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestValidationErrorEnvelope(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteFromError(rec, ValidationError(map[string]string{"pageId": "must be a uuid"}))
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

func TestGuardSetupErr(t *testing.T) {
	if err := GuardSetupErr(NewSetupGate(func() (bool, error) { return false, nil })); !errors.Is(err, ErrSetupRequired) {
		t.Errorf("incomplete setup: err = %v", err)
	}
	if err := GuardSetupErr(NewSetupGate(func() (bool, error) { return true, nil })); err != nil {
		t.Errorf("complete setup: err = %v", err)
	}
	if err := GuardSetupErr(nil); err != nil {
		t.Errorf("nil gate: err = %v", err)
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
