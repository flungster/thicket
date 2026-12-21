package file

// Files handlers (specs/api.md §2.5): multipart upload and content-addressed
// download. They implement the generated strict-server interface
// (specs/api.md §1.1, M2-T00). Authorization lives in the file service and
// internal/authz; service errors are mapped to *httpx.StatusError here and
// only here (Q-009=B, R1-F20).

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
)

// maxTextField bounds a non-file multipart part (pageId); the file part is
// bounded by the configured upload cap.
const maxTextField = 4096

// Handlers implements the OpenAPI strict-server methods for /files.
type Handlers struct {
	Service *Service
	Authn   *auth.Authenticator
	// Gate reports whether setup has run; these endpoints answer
	// 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	Gate *httpx.SetupGate
}

// NewHandlers builds the file handlers.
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

// PostFiles POST /files: multipart upload (field `file`, field `pageId`).
// The parts stream through the generated multipart reader; the file part is
// capped at the configured upload size while reading, so an oversized upload
// is rejected before anything is stored and never spools to disk (R1-F06).
func (h *Handlers) PostFiles(ctx context.Context, request openapi.PostFilesRequestObject) (openapi.PostFilesResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	if h.Service == nil {
		return nil, errors.New("file service not configured")
	}

	var pageID string
	var data []byte
	var filename string
	haveFile := false
	for {
		part, err := request.Body.NextPart()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, httpx.ValidationError(map[string]string{"body": "malformed multipart upload"})
		}
		switch {
		case part.FormName() == "pageId":
			b, _ := io.ReadAll(io.LimitReader(part, maxTextField))
			pageID = strings.TrimSpace(string(b))
		case part.FormName() == "file" && !haveFile:
			data, err = io.ReadAll(io.LimitReader(part, h.Service.MaxSize()+1))
			if err != nil {
				_ = part.Close()
				return nil, httpx.ValidationError(map[string]string{"body": "malformed multipart upload"})
			}
			if int64(len(data)) > h.Service.MaxSize() {
				_ = part.Close()
				return nil, &httpx.StatusError{
					Status:  http.StatusRequestEntityTooLarge,
					Code:    httpx.CodePayloadTooLarge,
					Message: "The upload is too large.",
				}
			}
			filename = part.FileName()
			haveFile = true
		}
		_ = part.Close()
	}
	if !haveFile {
		return nil, httpx.ValidationError(map[string]string{"file": "is required"})
	}
	id, err := uuid.Parse(pageID)
	if err != nil {
		return nil, httpx.ValidationError(map[string]string{"pageId": "must be a uuid"})
	}

	attachment, err := h.Service.Upload(ctx, u, id, filename, bytes.NewReader(data))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PostFiles201JSONResponse(toAPIFile(attachment)), nil
}

// GetFile GET /files/{fileId}/{filename}: the stored bytes. Authz is the
// owning page's readability; the filename is cosmetic (content is
// content-addressed).
func (h *Handlers) GetFile(ctx context.Context, request openapi.GetFileRequestObject) (openapi.GetFileResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	if h.Service == nil {
		return nil, errors.New("file service not configured")
	}
	id, err := uuid.Parse(request.FileId.String())
	if err != nil {
		return nil, httpx.ErrNotFound
	}

	attachment, err := h.Service.Get(ctx, id)
	if err != nil {
		return nil, mapError(err)
	}

	// The owning page decides access: a readable page serves its files.
	allowed, err := h.Service.CanDownload(ctx, u, attachment)
	if err != nil || !allowed {
		return nil, httpx.ErrNotFound
	}

	blob, err := h.Service.OpenBlob(ctx, attachment)
	if err != nil {
		return nil, httpx.ErrNotFound
	}
	return blobResponse{
		GetFile200ApplicationoctetStreamResponse: openapi.GetFile200ApplicationoctetStreamResponse{
			Body:          blob,
			ContentLength: int64(attachment.SizeBytes),
		},
		mime: attachment.MimeType,
	}, nil
}

// blobResponse streams the stored bytes with the download headers of
// specs/api.md §2.5. The generated writer cannot express them: the
// Content-Type comes from the database, images render inline and everything
// else downloads as an attachment.
type blobResponse struct {
	openapi.GetFile200ApplicationoctetStreamResponse
	mime string
}

func (r blobResponse) VisitGetFileResponse(w http.ResponseWriter) error {
	if rc, ok := r.Body.(io.ReadCloser); ok {
		defer func() { _ = rc.Close() }()
	}
	w.Header().Set("Content-Type", r.mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	if strings.HasPrefix(r.mime, "image/") {
		w.Header().Set("Content-Disposition", "inline")
	} else {
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("Content-Length", strconv.FormatInt(r.ContentLength, 10))
	if _, err := io.Copy(w, r.Body); err != nil {
		// Headers are already out; the connection just breaks.
		return nil
	}
	return nil
}

// toAPIFile maps a stored attachment to the API representation.
func toAPIFile(a Attachment) openapi.File {
	return openapi.File{
		Id:        openapi_types.UUID(a.ID),
		Url:       "/api/v1/files/" + a.ID.String() + "/" + a.Filename,
		Filename:  a.Filename,
		MimeType:  a.MimeType,
		SizeBytes: int(a.SizeBytes),
	}
}

// mapError maps file-service errors to the envelope.
func mapError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, ErrForbidden):
		return &httpx.StatusError{
			Status:  http.StatusForbidden,
			Code:    httpx.CodeForbidden,
			Message: "The page is not editable by you.",
		}
	case errors.Is(err, ErrDeniedType):
		return &httpx.StatusError{
			Status:  http.StatusUnsupportedMediaType,
			Code:    httpx.CodeUnsupportedMediaType,
			Message: "This file type cannot be uploaded.",
		}
	case errors.Is(err, ErrTooLarge):
		return &httpx.StatusError{
			Status:  http.StatusRequestEntityTooLarge,
			Code:    httpx.CodePayloadTooLarge,
			Message: "The upload is too large.",
		}
	default:
		return err
	}
}
