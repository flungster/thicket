// Package httpx holds the chi router, middleware stack, error envelope and
// JSON helpers (specs/api.md §1.2). Error codes are transient protocol
// values, not reference tables (standards §2).
package httpx

import (
	"errors"
	"log/slog"
	"net/http"
)

// Error codes from specs/api.md §1.2.
const (
	CodeValidationFailed     = "VALIDATION_FAILED"
	CodeUnauthenticated      = "UNAUTHENTICATED"
	CodeForbidden            = "FORBIDDEN"
	CodeNotFound             = "NOT_FOUND"
	CodeVersionConflict      = "VERSION_CONFLICT"
	CodeConflict             = "CONFLICT"
	CodeSetupComplete        = "SETUP_COMPLETE"
	CodePayloadTooLarge      = "PAYLOAD_TOO_LARGE"
	CodeUnsupportedMediaType = "UNSUPPORTED_MEDIA_TYPE"
	CodePreconditionRequired = "PRECONDITION_REQUIRED"
	CodeRateLimited          = "RATE_LIMITED"
	CodeSetupRequired        = "SETUP_REQUIRED"
	CodeMaintenance          = "MAINTENANCE"
	CodeInternal             = "INTERNAL"
)

// ErrorBody is the envelope every non-2xx response uses (specs/api.md §1.2).
type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail is the payload of the error envelope.
type ErrorDetail struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// WriteError sends the error envelope with the given HTTP status.
func WriteError(w http.ResponseWriter, status int, code, message string, details map[string]any) {
	WriteJSON(w, status, ErrorBody{Error: ErrorDetail{Code: code, Message: message, Details: details}})
}

// WriteValidationFailed is 400 VALIDATION_FAILED with details.fields per
// specs/api.md §1.2.
func WriteValidationFailed(w http.ResponseWriter, fields map[string]string) {
	WriteError(w, http.StatusBadRequest, CodeValidationFailed, "The request was invalid.",
		map[string]any{"fields": fields})
}

// WriteNotFound is 404 NOT_FOUND. The message never reveals existence
// (specs/api.md §1.2).
func WriteNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, CodeNotFound, "Not found.", nil)
}

// WriteInternal is 500 INTERNAL: generic message to the client, details are
// for the log only (specs/api.md §1.2).
func WriteInternal(w http.ResponseWriter) {
	WriteError(w, http.StatusInternalServerError, CodeInternal, "Something went wrong.", nil)
}

// StatusError is an error that maps onto an HTTP response: status, envelope
// code/message/details and optional extra response headers (e.g. Retry-After).
// Strict-server handlers return errors instead of writing responses; domain
// packages map their service errors to *StatusError and WriteFromError is the
// single writer (standards §5).
type StatusError struct {
	Status  int
	Code    string
	Message string
	Details map[string]any
	Headers http.Header
}

func (e *StatusError) Error() string { return e.Code + ": " + e.Message }

// ValidationError is 400 VALIDATION_FAILED with details.fields per
// specs/api.md §1.2.
func ValidationError(fields map[string]string) *StatusError {
	return &StatusError{
		Status:  http.StatusBadRequest,
		Code:    CodeValidationFailed,
		Message: "The request was invalid.",
		Details: map[string]any{"fields": fields},
	}
}

// Conflict is 409 CONFLICT: the request does not fit the current state.
func Conflict(message string) *StatusError {
	return &StatusError{Status: http.StatusConflict, Code: CodeConflict, Message: message}
}

// FieldConflict is a Conflict over one field's value, named in details.field.
func FieldConflict(field, message string) *StatusError {
	e := Conflict(message)
	e.Details = map[string]any{"field": field}
	return e
}

// VersionConflict is 409 VERSION_CONFLICT with details.currentVersion
// (specs/api.md §1.4).
func VersionConflict(message string, current int) *StatusError {
	return &StatusError{
		Status:  http.StatusConflict,
		Code:    CodeVersionConflict,
		Message: message,
		Details: map[string]any{"currentVersion": current},
	}
}

// Forbidden is 403 FORBIDDEN, for something the caller may see but not do;
// what they may not see is ErrNotFound (specs/api.md §1.6).
func Forbidden(message string) *StatusError {
	return &StatusError{Status: http.StatusForbidden, Code: CodeForbidden, Message: message}
}

// Sentinel responses shared by the domains (specs/api.md §1.2). Domain
// packages map their own sentinels onto these in their error mappers.
var (
	ErrUnauthenticated = &StatusError{
		Status:  http.StatusUnauthorized,
		Code:    CodeUnauthenticated,
		Message: "Sign in to continue.",
	}
	ErrNotFound = &StatusError{
		Status:  http.StatusNotFound,
		Code:    CodeNotFound,
		Message: "Not found.",
	}
	ErrAdminsOnly           = Forbidden("Admins only.")
	ErrPreconditionRequired = &StatusError{
		Status:  http.StatusPreconditionRequired,
		Code:    CodePreconditionRequired,
		Message: "If-Match is required.",
	}
	ErrUploadTooLarge = &StatusError{
		Status:  http.StatusRequestEntityTooLarge,
		Code:    CodePayloadTooLarge,
		Message: "The upload is too large.",
	}
	// ErrRateLimited answers every rate-limited endpoint (specs/api.md §1.5).
	ErrRateLimited = &StatusError{
		Status:  http.StatusTooManyRequests,
		Code:    CodeRateLimited,
		Message: "Too many attempts. Try again later.",
		Headers: http.Header{"Retry-After": []string{"60"}},
	}
	ErrSetupRequired = &StatusError{
		Status:  http.StatusServiceUnavailable,
		Code:    CodeSetupRequired,
		Message: "Setup has not been completed yet.",
	}
)

// WriteFromError is the single error writer for the strict-server error
// handler: a *StatusError writes its status, code, message, details and
// headers; anything else is logged with the request id and answered 500
// INTERNAL with the generic message (specs/api.md §1.2).
func WriteFromError(w http.ResponseWriter, r *http.Request, err error) {
	var se *StatusError
	if errors.As(err, &se) {
		for k, values := range se.Headers {
			for _, v := range values {
				w.Header().Add(k, v)
			}
		}
		WriteError(w, se.Status, se.Code, se.Message, se.Details)
		return
	}
	if writeTooLarge(w, err) {
		return
	}
	slog.ErrorContext(r.Context(), "request failed",
		"request_id", RequestIDFrom(r.Context()),
		"method", r.Method,
		"path", r.URL.Path,
		"error", err,
	)
	WriteInternal(w)
}

// WriteRequestError answers request-binding failures (undecodable body,
// bad parameter) with 400 VALIDATION_FAILED, and a body over the cap with 413
// PAYLOAD_TOO_LARGE (specs/api.md §1.2).
func WriteRequestError(w http.ResponseWriter, err error) {
	if writeTooLarge(w, err) {
		return
	}
	WriteError(w, http.StatusBadRequest, CodeValidationFailed, "The request was invalid.",
		map[string]any{"fields": map[string]string{"body": "invalid or malformed request body"}})
}

// writeTooLarge answers 413 when err comes from http.MaxBytesReader.
func writeTooLarge(w http.ResponseWriter, err error) bool {
	var tooLarge *http.MaxBytesError
	if !errors.As(err, &tooLarge) {
		return false
	}
	WriteError(w, http.StatusRequestEntityTooLarge, CodePayloadTooLarge, "The request is too large.", nil)
	return true
}
