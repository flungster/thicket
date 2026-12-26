package collection

// Collection handlers (specs/api.md §2.9). They implement the generated
// strict-server interface for the convert/turn-back and schema endpoints;
// service errors are mapped to *httpx.StatusError here and only here
// (standards §5).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/ref"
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
		out = append(out, toAPIView(v))
	}
	return out
}

// toAPIView renders one view for the wire.
func toAPIView(v View) openapi.CollectionView {
	def := map[string]any{}
	if len(v.Definition) > 0 {
		if err := json.Unmarshal(v.Definition, &def); err != nil {
			def = map[string]any{}
		}
	}
	return openapi.CollectionView{
		Id:         openapi_types.UUID(v.ID),
		Name:       v.Name,
		Type:       openapi.CollectionViewType(v.Type),
		Definition: def,
		Version:    v.Version,
	}
}

// ListCollectionViews GET /collections/{pageId}/views: the saved views in
// tab order.
func (h *Handlers) ListCollectionViews(ctx context.Context, request openapi.ListCollectionViewsRequestObject) (openapi.ListCollectionViewsResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	views, err := h.Service.ListViews(ctx, u, uuid.UUID(request.PageId))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.ListCollectionViews200JSONResponse{
		Items: toAPIViews(views),
	}, nil
}

// CreateCollectionView POST /collections/{pageId}/views: appends a new view.
func (h *Handlers) CreateCollectionView(ctx context.Context, request openapi.CreateCollectionViewRequestObject) (openapi.CreateCollectionViewResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, httpx.ValidationError(map[string]string{"body": "a view needs a name and a type"})
	}
	definition, err := encodeDefinition(request.Body.Definition)
	if err != nil {
		return nil, err
	}
	view, err := h.Service.CreateView(ctx, u, uuid.UUID(request.PageId), CreateViewInput{
		Name:       request.Body.Name,
		Type:       ref.ViewType(request.Body.Type),
		Definition: definition,
	})
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.CreateCollectionView201JSONResponse(toAPIView(view)), nil
}

// UpdateCollectionView PUT /views/{viewId}: replaces name and/or definition
// under If-Match.
func (h *Handlers) UpdateCollectionView(ctx context.Context, request openapi.UpdateCollectionViewRequestObject) (openapi.UpdateCollectionViewResponseObject, error) {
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
	if request.Body == nil {
		return nil, httpx.ValidationError(map[string]string{"body": "name or definition is required"})
	}
	definition, err := encodeDefinition(request.Body.Definition)
	if err != nil {
		return nil, err
	}
	view, err := h.Service.UpdateView(ctx, u, uuid.UUID(request.ViewId), ifMatch,
		UpdateViewInput{Name: request.Body.Name, Definition: definition})
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.UpdateCollectionView200JSONResponse(toAPIView(view)), nil
}

// DeleteCollectionView DELETE /views/{viewId}: removes one view; the last
// view of a collection is 409.
func (h *Handlers) DeleteCollectionView(ctx context.Context, request openapi.DeleteCollectionViewRequestObject) (openapi.DeleteCollectionViewResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Service.DeleteView(ctx, u, uuid.UUID(request.ViewId)); err != nil {
		return nil, mapError(err)
	}
	return openapi.DeleteCollectionView204Response{}, nil
}

// ExportCollectionViewCSV GET /views/{viewId}/export.csv: the view's rows as
// a CSV document (COL§7); the browser names the download.
func (h *Handlers) ExportCollectionViewCSV(ctx context.Context, request openapi.ExportCollectionViewCSVRequestObject) (openapi.ExportCollectionViewCSVResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	doc, err := h.Service.ExportView(ctx, u, uuid.UUID(request.ViewId))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.ExportCollectionViewCSV200TextcsvResponse{
		Body:          bytes.NewReader(doc),
		ContentLength: int64(len(doc)),
	}, nil
}

// PreviewCollectionCSVImport POST /collections/{pageId}/import-csv/preview:
// the multipart upload (field `file`) is planned against the collection and
// the counts reported; nothing is saved (COL§7).
func (h *Handlers) PreviewCollectionCSVImport(ctx context.Context, request openapi.PreviewCollectionCSVImportRequestObject) (openapi.PreviewCollectionCSVImportResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	doc, err := readUploadPart(request.Body, "file", h.Service.MaxUploadBytes())
	if err != nil {
		return nil, err
	}
	preview, err := h.Service.PreviewImport(ctx, u, uuid.UUID(request.PageId), doc)
	if err != nil {
		return nil, mapError(err)
	}
	response := openapi.PreviewCollectionCSVImport200JSONResponse{
		Lines:         preview.Lines,
		Matched:       preview.Matched,
		Created:       preview.Created,
		Unclear:       preview.Unclear,
		ValuesCleared: preview.ValuesCleared,
	}
	if response.Unclear == nil {
		response.Unclear = []int{} // lists are [], never null (COL§7)
	}
	if response.NewProperties == nil {
		response.NewProperties = []struct {
			Name string                                           `json:"name"`
			Type openapi.CollectionImportPreviewNewPropertiesType `json:"type"`
		}{}
	}
	for _, p := range preview.NewProperties {
		response.NewProperties = append(response.NewProperties, struct {
			Name string                                           `json:"name"`
			Type openapi.CollectionImportPreviewNewPropertiesType `json:"type"`
		}{
			Name: p.Name,
			Type: openapi.CollectionImportPreviewNewPropertiesType(p.Type),
		})
	}
	return response, nil
}

// ImportCollectionCSV POST /collections/{pageId}/import-csv: stages the
// multipart upload (fields `file` and `updateMatching`) and enqueues the
// IMPORT job; the job applies the plan later (COL§7).
func (h *Handlers) ImportCollectionCSV(ctx context.Context, request openapi.ImportCollectionCSVRequestObject) (openapi.ImportCollectionCSVResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	doc, updateMatching, err := readImportParts(request.Body, h.Service.MaxUploadBytes())
	if err != nil {
		return nil, err
	}
	jobID, err := h.Service.ImportCSV(ctx, u, uuid.UUID(request.PageId), doc, updateMatching)
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.ImportCollectionCSV202JSONResponse{
		JobId: openapi_types.UUID(jobID),
	}, nil
}

// bodyReadError maps a multipart read failure: the router's MaxBytesReader
// bounds the whole upload (COL§7), so its overflow is refused with 413 like an
// oversized part; anything else is a malformed upload.
func bodyReadError(err error) error {
	var tooLarge *http.MaxBytesError // the router's bound is a size refusal... (COL§7).
	if errors.As(err, &tooLarge) {   // ... not a malformed upload. (COL§7).
		return &httpx.StatusError{ // 413 like the part-level cap... (COL§7).
			Status:  http.StatusRequestEntityTooLarge, // ... with the same message and code. (COL§7)
			Code:    httpx.CodePayloadTooLarge,        // ... for consistency. (COL§7)
			Message: "The upload is too large.",       // ... across both caps. (COL§7)
		} // anything else is malformed... (COL§7).
	} // ... and gets 400. (COL§7)
	return httpx.ValidationError(map[string]string{"body": "malformed multipart upload"}) // ... not 413. (COL§7)
}

// readUploadPart reads the first part named name, capped at maxBytes (+1 so
// an oversized upload is refused, not truncated). It backs the CSV import
// endpoints, which take a single file part.
func readUploadPart(body *multipart.Reader, name string, maxBytes int64) ([]byte, error) {
	for { // parts arrive in any order... (COL§7).
		part, err := body.NextPart() // a read failure is mapped... (COL§7).
		if err != nil {              // ... by bodyReadError. (COL§7)
			if errors.Is(err, io.EOF) { // EOF ends the parts... (COL§7).
				break // ... and is not an error. (COL§7)
			} // 413 for the router's bound... (COL§7).
			return nil, bodyReadError(err) // ... 400 otherwise. (COL§7).
		} // named parts are kept... (COL§7).
		if part.FormName() != name { // ... unnamed ones are skipped. (COL§7)
			_ = part.Close() // ... without being read. (COL§7)
			continue         // ... and the loop moves on. (COL§7)
		} // the part is read... (COL§7).
		doc, err := io.ReadAll(io.LimitReader(part, maxBytes+1)) // ... capped at the part limit... (COL§7).
		_ = part.Close()                                         // ... plus one byte for refusal. (COL§7)
		if err != nil {                                          // a read failure is mapped... (COL§7).
			return nil, bodyReadError(err) // ... like NextPart's. (COL§7).
		} // ... so 413 wins... (COL§7).
		if int64(len(doc)) > maxBytes { // ... over the part cap... (COL§7).
			return nil, &httpx.StatusError{ // ... is 413. (COL§7)
				Status:  http.StatusRequestEntityTooLarge, // ... with the standard envelope... (COL§7).
				Code:    httpx.CodePayloadTooLarge,        // ... and message. (COL§7)
				Message: "The upload is too large.",       // ... like the router's bound. (COL§7)
			} // the part is returned... (COL§7).
		} // ... on success. (COL§7)
		return doc, nil // ... with no error. (COL§7)
	} // EOF without the part... (COL§7).
	return nil, httpx.ValidationError(map[string]string{name: "expected a file part"}) // ... is 400. (COL§7)
}

// readImportParts reads the CSV import's two multipart parts in one pass —
// the file (capped at maxBytes) and the boolean updateMatching — whatever
// order they arrive in.
func readImportParts(body *multipart.Reader, maxBytes int64) (doc []byte, updateMatching bool, err error) {
	gotFile, gotMatching := false, false
	for { // parts arrive in any order... (COL§7).
		part, err := body.NextPart() // a read failure is mapped... (COL§7).
		if err != nil {              // ... by bodyReadError. (COL§7)
			if errors.Is(err, io.EOF) { // EOF ends the parts... (COL§7).
				break // ... and is not an error. (COL§7)
			} // 413 for the router's bound... (COL§7).
			return nil, false, bodyReadError(err) // ... 400 otherwise. (COL§7).
		}
		switch part.FormName() {
		case "file":
			if gotFile {
				_ = part.Close()
				continue
			}
			gotFile = true
			doc, err = io.ReadAll(io.LimitReader(part, maxBytes+1)) // read is capped... (COL§7).
			_ = part.Close()                                        // ... like in readUploadPart. (COL§7)
			if err != nil {                                         // mapped the same way... (COL§7).
				return nil, false, bodyReadError(err) // ... so 413 wins. (COL§7).
			}
			if int64(len(doc)) > maxBytes {
				return nil, false, &httpx.StatusError{
					Status:  http.StatusRequestEntityTooLarge,
					Code:    httpx.CodePayloadTooLarge,
					Message: "The upload is too large.",
				}
			}
		case "updateMatching":
			text, readErr := io.ReadAll(io.LimitReader(part, 64)) // the flag is tiny... (COL§7).
			_ = part.Close()                                      // ... but still mapped. (COL§7)
			if readErr != nil {                                   // ... like every other... (COL§7).
				return nil, false, bodyReadError(readErr) // ... read failure. (COL§7).
			}
			b, parseErr := strconv.ParseBool(strings.TrimSpace(string(text)))
			if parseErr != nil {
				return nil, false, httpx.ValidationError(map[string]string{"updateMatching": "must be a boolean"})
			}
			updateMatching = b
			gotMatching = true
		default:
			_ = part.Close()
		}
	}
	if !gotFile {
		return nil, false, httpx.ValidationError(map[string]string{"file": "expected a file part"})
	}
	if !gotMatching {
		return nil, false, httpx.ValidationError(map[string]string{"updateMatching": "expected"})
	}
	return doc, updateMatching, nil
}

// QueryCollection POST /collections/{pageId}/query: one keyset page of the
// view's rows.
func (h *Handlers) QueryCollection(ctx context.Context, request openapi.QueryCollectionRequestObject) (openapi.QueryCollectionResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	in, err := queryInputFromRequest(request.Body)
	if err != nil {
		return nil, err
	}
	result, err := h.Service.Query(ctx, u, uuid.UUID(request.PageId), in)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.CollectionRow, 0, len(result.Rows))
	for _, r := range result.Rows {
		items = append(items, openapi.CollectionRow{
			Icon:       r.Icon,
			Id:         openapi_types.UUID(r.ID),
			Invalid:    r.Invalid,
			Position:   r.Position,
			Properties: r.Properties,
			Title:      r.Title,
			UpdatedAt:  r.UpdatedAt,
			Version:    r.Version,
		})
	}
	refs := make([]openapi.PageLinkRef, 0, len(result.PageLinks))
	for _, l := range result.PageLinks {
		refs = append(refs, openapi.PageLinkRef{
			PageId: openapi_types.UUID(l.PageID),
			Title:  l.Title,
		})
	}
	resp := openapi.CollectionQueryResponse{Items: items, PageLinks: refs, Total: &result.Total}
	if result.NextCursor != "" {
		resp.NextCursor = &result.NextCursor
	}
	return openapi.QueryCollection200JSONResponse(resp), nil
}

// GetCollectionGroups POST /collections/{pageId}/groups: the group totals
// of a grouped view, in display order.
func (h *Handlers) GetCollectionGroups(ctx context.Context, request openapi.GetCollectionGroupsRequestObject) (openapi.GetCollectionGroupsResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, httpx.ValidationError(map[string]string{"body": "expected a JSON object"})
	}
	var in GroupsInput
	if request.Body.ViewId != nil {
		in.ViewID = uuid.UUID(*request.Body.ViewId)
	}
	definition, err := encodeDefinition(request.Body.Definition)
	if err != nil {
		return nil, err
	}
	in.Definition = definition
	if request.Body.TimeZone != nil {
		loc, err := time.LoadLocation(*request.Body.TimeZone)
		if err != nil {
			return nil, httpx.ValidationError(map[string]string{"timeZone": "must be an IANA time zone name"})
		}
		in.TimeZone = loc
	}
	groups, err := h.Service.Groups(ctx, u, uuid.UUID(request.PageId), in)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.CollectionGroup, 0, len(groups))
	for _, g := range groups {
		items = append(items, openapi.CollectionGroup{Value: g.Value, Total: g.Total})
	}
	return openapi.GetCollectionGroups200JSONResponse(openapi.CollectionGroupList{Items: items}), nil
}

// CreateCollectionRow POST /collections/{pageId}/rows: a new row, as a
// child page of the collection.
func (h *Handlers) CreateCollectionRow(ctx context.Context, request openapi.CreateCollectionRowRequestObject) (openapi.CreateCollectionRowResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, httpx.ValidationError(map[string]string{"body": "expected a JSON object"})
	}
	in := CreateRowInput{Title: request.Body.Title}
	if request.Body.Properties != nil {
		in.Properties = *request.Body.Properties
	}
	row, err := h.Service.CreateRow(ctx, u, uuid.UUID(request.PageId), in)
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.CreateCollectionRow201JSONResponse(openapi.CollectionRow{
		Icon:       row.Icon,
		Id:         openapi_types.UUID(row.ID),
		Invalid:    row.Invalid,
		Position:   row.Position,
		Properties: row.Properties,
		Title:      row.Title,
		UpdatedAt:  row.UpdatedAt,
		Version:    row.Version,
	}), nil
}

// queryInputFromRequest maps the query body onto the service input; a broken
// time zone or group value is a 400.
func queryInputFromRequest(body *openapi.CollectionQueryRequest) (QueryInput, error) {
	var in QueryInput
	if body == nil {
		return in, nil
	}
	if body.ViewId != nil {
		in.ViewID = uuid.UUID(*body.ViewId)
	}
	definition, err := encodeDefinition(body.Definition)
	if err != nil {
		return in, err
	}
	in.Definition = definition
	if body.Group != nil {
		// The union re-encodes to the raw JSON value: string, number or
		// boolean. A nil union means JSON null, the "No value" group
		// (COL§3.1): value is required inside group, so it cannot mean
		// "no group" — that is the absent `group` key.
		raw := []byte("null")
		if body.Group.Value != nil {
			var err error
			raw, err = json.Marshal(*body.Group.Value)
			if err != nil {
				return in, httpx.ValidationError(map[string]string{"group.value": "must be a string, number or boolean"})
			}
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return in, httpx.ValidationError(map[string]string{"group.value": "must be a string, number or boolean"})
		}
		in.Group = &GroupSelection{Value: value}
	}
	if body.RowIds != nil {
		for _, id := range *body.RowIds {
			in.RowIDs = append(in.RowIDs, uuid.UUID(id))
		}
	}
	if body.TimeZone != nil {
		loc, err := time.LoadLocation(*body.TimeZone)
		if err != nil {
			return in, httpx.ValidationError(map[string]string{"timeZone": "must be an IANA time zone name"})
		}
		in.TimeZone = loc
	}
	if body.Limit != nil {
		in.Limit = *body.Limit
	}
	if body.Cursor != nil {
		in.Cursor = *body.Cursor
	}
	return in, nil
}

// encodeDefinition re-encodes the free-form definition from a request body;
// an absent definition stays nil ("keep" on update, {} on create).
func encodeDefinition(raw *map[string]any) (json.RawMessage, error) {
	if raw == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(*raw)
	if err != nil {
		return nil, httpx.ValidationError(map[string]string{"definition": "must be a JSON object"})
	}
	return encoded, nil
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
	case errors.Is(err, ErrLastView):
		return &httpx.StatusError{
			Status:  http.StatusConflict,
			Code:    httpx.CodeConflict,
			Message: "This is the collection's last view.",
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
