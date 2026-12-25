package collection

// Collection handlers (specs/api.md §2.9). They implement the generated
// strict-server interface for the convert/turn-back and schema endpoints;
// service errors are mapped to *httpx.StatusError here and only here
// (standards §5).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// Handlers implements the OpenAPI strict-server methods for the collection
// endpoints owned by M5-T02a.
type Handlers struct {
	Service *Service
	Authn   *auth.Authenticator
	// Gate reports whether setup has run; these endpoints answer
	// 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	Gate *httpx.SetupGate
}

// NewHandlers builds the collection handlers.
func NewHandlers(service *Service, authn *auth.Authenticator, gate *httpx.SetupGate) *Handlers {
	return &Handlers{Service: service, Authn: authn, Gate: gate}
}

// caller runs the setup gate and resolves the signed-in user.
func (h *Handlers) caller(ctx context.Context) (auth.User, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return auth.User{}, err
	}
	u, err := h.Authn.User(httpx.RequestFrom(ctx))
	if err != nil {
		return auth.User{}, httpx.ErrUnauthenticated
	}
	return u, nil
}

// ConvertPageToCollection POST /pages/{pageId}/collection: converts the
// page and returns the fresh schema and views.
func (h *Handlers) ConvertPageToCollection(ctx context.Context, request openapi.ConvertPageToCollectionRequestObject) (openapi.ConvertPageToCollectionResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	doc, views, err := h.Service.Convert(ctx, u, uuid.UUID(request.PageId))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.ConvertPageToCollection200JSONResponse{
		Schema: toAPISchema(doc),
		Views:  toAPIViews(views),
	}, nil
}

// DeletePageCollection DELETE /pages/{pageId}/collection: turns the page
// back into an ordinary page.
func (h *Handlers) DeletePageCollection(ctx context.Context, request openapi.DeletePageCollectionRequestObject) (openapi.DeletePageCollectionResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Service.TurnBack(ctx, u, uuid.UUID(request.PageId)); err != nil {
		return nil, mapError(err)
	}
	return openapi.DeletePageCollection204Response{}, nil
}

// GetCollectionSchema GET /collections/{pageId}/schema: the schema document
// with its version as ETag.
func (h *Handlers) GetCollectionSchema(ctx context.Context, request openapi.GetCollectionSchemaRequestObject) (openapi.GetCollectionSchemaResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	doc, version, err := h.Service.GetSchema(ctx, u, uuid.UUID(request.PageId))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.GetCollectionSchema200JSONResponse{
		Body:    toAPISchema(doc),
		Headers: openapi.GetCollectionSchema200ResponseHeaders{ETag: etag(version)},
	}, nil
}

// PutCollectionSchema PUT /collections/{pageId}/schema: replaces the schema
// under If-Match.
func (h *Handlers) PutCollectionSchema(ctx context.Context, request openapi.PutCollectionSchemaRequestObject) (openapi.PutCollectionSchemaResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	ifMatch := (*int)(nil)
	if request.Params.IfMatch != nil && *request.Params.IfMatch != "" {
		v, err := parseIfMatch(*request.Params.IfMatch)
		if err != nil {
			return nil, err
		}
		ifMatch = &v
	}
	doc, err := parseSchemaBody(request.Body.Schema)
	if err != nil {
		return nil, err
	}
	var renames []OptionRename
	if request.Body.OptionRenames != nil {
		for _, r := range *request.Body.OptionRenames {
			renames = append(renames, OptionRename{Key: r.Key, From: r.From, To: r.To})
		}
	}
	newDoc, version, jobIDs, err := h.Service.PutSchema(ctx, u, uuid.UUID(request.PageId), ifMatch,
		PutInput{Schema: doc, OptionRenames: renames})
	if err != nil {
		return nil, mapError(err)
	}
	ids := make([]openapi_types.UUID, 0, len(jobIDs))
	for _, id := range jobIDs {
		ids = append(ids, openapi_types.UUID(id))
	}
	return openapi.PutCollectionSchema200JSONResponse{
		Body: openapi.CollectionSchemaUpdateResponse{
			Schema: toAPISchema(newDoc),
			JobIds: ids,
		},
		Headers: openapi.PutCollectionSchema200ResponseHeaders{ETag: etag(version)},
	}, nil
}

// parseSchemaBody re-encodes the free-form request schema and validates it
// (COL§2); decode failures are 400s with a body-level field.
func parseSchemaBody(raw openapi.CollectionSchema) (Schema, error) {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return Schema{}, httpx.ValidationError(map[string]string{"schema": "must be a JSON object"})
	}
	doc, err := ParseSchema(encoded)
	if err != nil {
		var invalid validation.Errors
		if errors.As(err, &invalid) {
			return Schema{}, httpx.ValidationError(invalid)
		}
		return Schema{}, httpx.ValidationError(map[string]string{"schema": "must be a valid schema document"})
	}
	return doc, nil
}

// toAPISchema renders a schema for the wire. ParseSchema guarantees the
// document is valid, so the encode cannot fail here.
func toAPISchema(doc Schema) openapi.CollectionSchema {
	encoded, err := Encode(doc)
	if err != nil {
		return openapi.CollectionSchema{}
	}
	var out openapi.CollectionSchema
	if err := json.Unmarshal(encoded, &out); err != nil {
		return openapi.CollectionSchema{}
	}
	return out
}

// toAPIViews renders views for the wire.
func toAPIViews(views []View) []openapi.CollectionView {
	out := make([]openapi.CollectionView, 0, len(views))
	for _, v := range views {
		def := map[string]any{}
		if len(v.Definition) > 0 {
			if err := json.Unmarshal(v.Definition, &def); err != nil {
				def = map[string]any{}
			}
		}
		out = append(out, openapi.CollectionView{
			Id:         openapi_types.UUID(v.ID),
			Name:       v.Name,
			Type:       openapi.CollectionViewType(v.Type),
			Definition: def,
		})
	}
	return out
}

// parseIfMatch reads the quoted version from an If-Match header.
func parseIfMatch(header string) (int, error) {
	v := strings.Trim(strings.TrimSpace(header), `"`)
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0, httpx.ValidationError(map[string]string{"If-Match": "must be the ETag version, e.g. \"7\""})
	}
	return n, nil
}

// etag formats the ETag header value per specs/api.md §1.4.
func etag(version int) *string {
	v := `"` + strconv.Itoa(version) + `"`
	return &v
}

// mapError maps collection service errors to the envelope (specs/api.md
// §1.2, §1.4, §1.6, §2.9).
func mapError(err error) error {
	var conflict *VersionConflictError
	var invalid validation.Errors
	switch {
	case errors.As(err, &invalid):
		return httpx.ValidationError(invalid)
	case errors.As(err, &conflict):
		return &httpx.StatusError{
			Status:  http.StatusConflict,
			Code:    httpx.CodeVersionConflict,
			Message: "The schema was changed by someone else.",
			Details: map[string]any{"currentVersion": conflict.Current},
		}
	case errors.Is(err, ErrVersionMissing):
		return &httpx.StatusError{
			Status:  http.StatusPreconditionRequired,
			Code:    httpx.CodePreconditionRequired,
			Message: "If-Match is required.",
		}
	case errors.Is(err, ErrAlreadyCollection):
		return &httpx.StatusError{
			Status:  http.StatusConflict,
			Code:    httpx.CodeConflict,
			Message: "This page is already a collection.",
		}
	case errors.Is(err, ErrNotCollection):
		return &httpx.StatusError{
			Status:  http.StatusConflict,
			Code:    httpx.CodeConflict,
			Message: "This page is not a collection.",
		}
	case errors.Is(err, ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, ErrForbidden):
		return &httpx.StatusError{
			Status:  http.StatusForbidden,
			Code:    httpx.CodeForbidden,
			Message: "You are not allowed to change this collection.",
		}
	default:
		return err
	}
}
