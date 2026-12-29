// handlers.go — the OpenAPI strict-server handlers for /exports
// (specs/api.md §2.10). Business logic lives in the service; here the
// request is decoded, the service error mapped onto the envelope and the
// finished archive streamed with its download headers.

package transfer

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Handlers implements the OpenAPI strict-server methods for /exports and
// the import upload; maxImportBytes is THICKET_MAX_IMPORT_MB in bytes, the
// body cap of POST /imports.
type Handlers struct {
	Service        *Service
	maxImportBytes int64
}

// NewHandlers builds the export and import handlers.
func NewHandlers(svc *Service, maxImportBytes int64) *Handlers {
	return &Handlers{Service: svc, maxImportBytes: maxImportBytes}
}

// PostImport POST /imports: the authz-checked upload that stages the
// archive and enqueues the IMPORT job (API§2.10). The ZIP streams straight to
// disk, never buffered in memory (R7-F28); ImportUpload renames it into the
// job's directory inside one transaction (R7-F12).
func (h *Handlers) PostImport(ctx context.Context, request openapi.PostImportRequestObject) (openapi.PostImportResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}

	f, err := h.Service.openStagedUpload() // 500 when the staging root is unusable
	if err != nil {
		return nil, err
	}
	staged := f.Name()
	fields, err := streamImportParts(request.Body, f, h.maxImportBytes) // R7-F28: file part to disk
	_ = f.Close()
	if err != nil {
		removeStagedFile(staged) // refused before ImportUpload ran: drop the temp file
		return nil, err
	}

	reject := func(err error) (openapi.PostImportResponseObject, error) {
		removeStagedFile(staged) // validation refused the request: drop the temp file
		return nil, err
	}

	source := fields["source"]
	switch source { // the generated ref keys (R7-F19)
	case string(ref.ImportSourceThicket), string(ref.ImportSourceMarkdown), string(ref.ImportSourceObsidian):
	default:
		return reject(httpx.ValidationError(map[string]string{
			"source": "must be THICKET, MARKDOWN or OBSIDIAN",
		}))
	}
	in := ImportInput{Source: source, StagedPath: staged} // consumed (renamed or removed) by ImportUpload
	if s := fields["spaceId"]; s != "" {
		id, bad := parseUUIDText(s, "spaceId")
		if bad != nil {
			return reject(bad)
		}
		in.SpaceID = id
	}
	if p := fields["parentId"]; p != "" {
		id, bad := parseUUIDText(p, "parentId")
		if bad != nil {
			return reject(bad)
		}
		in.ParentID = id
	}

	row, err := h.Service.ImportUpload(ctx, u, in) // ImportUpload cleans up staged on failure
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PostImport202JSONResponse{
		JobId: openapi_types.UUID(row.ID.Bytes),
	}, nil
}

// streamImportParts reads the multipart body of POST /imports (R7-F28): the
// text fields stay in memory, and the first file part streams to dest — never
// buffered whole. Its errors are ready to return: 413 for a part over its cap
// or the router's body limit, 400 for a malformed body or a missing file.
func streamImportParts(r *multipart.Reader, dest io.Writer, maxFile int64) (map[string]string, error) {
	fields := map[string]string{}
	fileSeen := false
	for {
		part, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, importPartError(err)
		}
		switch part.FormName() {
		case "file": // THICKET_MAX_IMPORT_MB (CFG§1.1), enforced while streaming
			if fileSeen {
				continue // NextPart discards what is left of it (ReadParts semantics)
			}
			fileSeen = true
			n, err := io.Copy(dest, io.LimitReader(part, maxFile+1))
			if err != nil {
				return nil, importPartError(err)
			}
			if n > maxFile {
				return nil, httpx.ErrUploadTooLarge
			}
		case "source", "spaceId", "parentId": // small text fields (ReadParts semantics)
			if _, seen := fields[part.FormName()]; !seen {
				data, err := io.ReadAll(io.LimitReader(part, httpx.MaxTextPart+1))
				if err != nil {
					return nil, importPartError(err)
				}
				if int64(len(data)) > httpx.MaxTextPart {
					return nil, httpx.ErrUploadTooLarge
				}
				fields[part.FormName()] = strings.TrimSpace(string(data)) // Part.Text() trims too
			}
		default:
			continue // NextPart discards what is left of it (ReadParts semantics)
		}
	}
	if !fileSeen {
		return nil, httpx.ValidationError(map[string]string{"file": "is required"})
	}
	return fields, nil
}

// importPartError tells an upload that hit the router's body cap from a malformed one.
func importPartError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return httpx.ErrUploadTooLarge
	}
	return httpx.ValidationError(map[string]string{"body": "malformed multipart upload"})
}

// parseUUIDText parses one optional text field.
func parseUUIDText(text, field string) (uuid.UUID, error) {
	id, err := uuid.Parse(text)
	if err != nil {
		return uuid.UUID{}, httpx.ValidationError(map[string]string{field: "must be a uuid"})
	}
	return id, nil
}

// mapError maps the service errors of imports and exports onto the envelope
// (specs/api.md §1.4, API§2.10): unknown targets answer 404 (never 403), and
// the two admin-only actions keep their own messages.
func mapError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, ErrImportForbidden):
		return httpx.Forbidden("Recreating spaces from an archive is for admins.")
	case errors.Is(err, ErrForbidden):
		return httpx.Forbidden("Workspace exports are for admins.")
	default:
		return err
	}
}

// ListExportFormats GET /exports/formats: the formats this instance offers.
func (h *Handlers) ListExportFormats(ctx context.Context, _ openapi.ListExportFormatsRequestObject) (openapi.ListExportFormatsResponseObject, error) {
	if _, err := auth.Caller(ctx); err != nil {
		return nil, err
	}
	return openapi.ListExportFormats200JSONResponse{
		Items: h.Service.Formats(ctx),
	}, nil
}

// CreateExport POST /exports: authz-check the scope and enqueue the job.
func (h *Handlers) CreateExport(ctx context.Context, request openapi.CreateExportRequestObject) (openapi.CreateExportResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	if request.Body == nil {
		return nil, httpx.ValidationError(map[string]string{"body": "is required"})
	}
	in, bad := h.parseCreateInput(*request.Body)
	if bad != nil {
		return nil, bad
	}
	row, err := h.Service.Create(ctx, u, in)
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.CreateExport202JSONResponse{
		JobId: openapi_types.UUID(row.ID.Bytes),
	}, nil
}

// parseCreateInput validates the request body and maps it onto the service
// input; the second return is the 400 to answer, if any.
func (h *Handlers) parseCreateInput(body openapi.ExportRequest) (CreateInput, error) {
	in := CreateInput{}
	scope := ref.ExportScope(body.Scope)
	if !scope.Valid() {
		return in, httpx.ValidationError(map[string]string{"scope": "must be PAGE, PAGE_TREE, SPACE or WORKSPACE"})
	}
	in.Scope = scope

	switch string(body.Format) { // the generated ref keys (R7-F19)
	case string(ref.ExportFormatMarkdownZip), string(ref.ExportFormatHtml):
		in.Format = string(body.Format)
	case string(ref.ExportFormatPdf):
		if !h.Service.PDFOffered() {
			return in, httpx.ValidationError(map[string]string{"format": "this format is not offered by this instance"})
		}
		in.Format = string(body.Format)
	default:
		return in, httpx.ValidationError(map[string]string{"format": "this format is not offered by this instance"})
	}

	linkStyle, err := ParseLinkStyle(string(deref(body.LinkStyle)))
	if err != nil {
		return in, httpx.ValidationError(map[string]string{"linkStyle": "must be WIKI or RELATIVE"})
	}
	in.LinkStyle = linkStyle

	switch scope {
	case ref.ExportScopePage, ref.ExportScopePageTree:
		id, bad := parseID(body.PageId, "pageId")
		if bad != nil {
			return in, bad
		}
		in.PageID = id
	case ref.ExportScopeSpace:
		id, bad := parseID(body.SpaceId, "spaceId")
		if bad != nil {
			return in, bad
		}
		in.SpaceID = id
	case ref.ExportScopeWorkspace:
	default:
		return in, httpx.ValidationError(map[string]string{"scope": "must be PAGE, PAGE_TREE, SPACE or WORKSPACE"})
	}
	// HTML and PDF cover a single page only (API§2.10, MD§5.1).
	if in.Format == string(ref.ExportFormatHtml) || in.Format == string(ref.ExportFormatPdf) {
		if scope != ref.ExportScopePage {
			return in, httpx.ValidationError(map[string]string{
				"format": "HTML and PDF export require scope PAGE",
			})
		}
	}
	return in, nil
}

func parseID(id *openapi_types.UUID, field string) (uuid.UUID, error) {
	if id == nil {
		return uuid.UUID{}, httpx.ValidationError(map[string]string{field: "is required for this scope"})
	}
	return uuid.UUID(*id), nil
}

func deref[T any](v *T) T {
	if v == nil {
		var zero T
		return zero
	}
	return *v
}

// DownloadExport GET /exports/{jobId}/download: the finished archive.
func (h *Handlers) DownloadExport(ctx context.Context, request openapi.DownloadExportRequestObject) (openapi.DownloadExportResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	id := uuid.UUID(request.JobId)
	body, name, size, err := h.Service.Download(ctx, u, id)
	if err != nil {
		return nil, mapError(err)
	}
	return fileResponse{
		DownloadExport200ApplicationoctetStreamResponse: openapi.DownloadExport200ApplicationoctetStreamResponse{
			Body:          body,
			ContentLength: size,
		},
		filename: name,
	}, nil
}

// contentTypeOf names the media type of the export file from its extension.
func contentTypeOf(name string) string {
	if strings.HasSuffix(name, ".html") {
		return "text/html; charset=utf-8"
	}
	if strings.HasSuffix(name, ".pdf") {
		return "application/pdf"
	}
	return "application/zip"
}

// fileResponse streams the exported file with its download headers; the
// generated writer cannot express them (specs/api.md §1.6 keeps
// non-creators at 404).
type fileResponse struct {
	openapi.DownloadExport200ApplicationoctetStreamResponse
	filename string
}

func (r fileResponse) VisitDownloadExportResponse(w http.ResponseWriter) error {
	if rc, ok := r.Body.(io.ReadCloser); ok {
		defer func() { _ = rc.Close() }()
	}
	w.Header().Set("Content-Type", contentTypeOf(r.filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", ContentDisposition(r.filename))
	w.Header().Set("Content-Length", strconv.FormatInt(r.ContentLength, 10))
	if _, err := io.Copy(w, r.Body); err != nil {
		// Headers are already out; the connection just breaks.
		return nil
	}
	return nil
}
