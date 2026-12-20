// Package httpx holds the chi router, middleware stack, error envelope and
// JSON helpers (specs/api.md §1.2). Error codes are transient protocol
// values, not reference tables (standards §2).
package httpx

import "net/http"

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
