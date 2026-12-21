package api

// Files handlers (specs/api.md §2.5): multipart upload and content-addressed
// download. Authorization lives in the file service and internal/authz.

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
)

// maxMultipartMemory bounds the in-memory part of ParseMultipartForm; the
// file part spills to a temp file beyond it.
const maxMultipartMemory = 1 << 20

// PostFiles POST /files: multipart upload (field `file`, field `pageId`).
func (s *Server) PostFiles(w http.ResponseWriter, r *http.Request) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	if s.deps.File == nil {
		httpx.WriteInternal(w)
		return
	}

	// The body cap applies before parsing, so an oversized upload never
	// spools to disk (R1-F06): the cap is the file limit plus the
	// multipart overhead (boundaries, headers, the pageId field).
	r.Body = http.MaxBytesReader(w, r.Body, s.deps.File.MaxSize()+maxMultipartMemory)
	if err := r.ParseMultipartForm(maxMultipartMemory); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpx.WriteError(w, http.StatusRequestEntityTooLarge, httpx.CodePayloadTooLarge,
				"The upload is too large.", nil)
			return
		}
		httpx.WriteValidationFailed(w, map[string]string{"body": "malformed multipart upload"})
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	pageID, err := uuid.Parse(r.FormValue("pageId"))
	if err != nil {
		httpx.WriteValidationFailed(w, map[string]string{"pageId": "must be a uuid"})
		return
	}
	parts := r.MultipartForm.File["file"]
	if len(parts) == 0 {
		httpx.WriteValidationFailed(w, map[string]string{"file": "is required"})
		return
	}
	header := parts[0]

	f, err := header.Open()
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	defer func() { _ = f.Close() }()

	attachment, err := s.deps.File.Upload(r.Context(), u, pageID, header.Filename, f)
	if err != nil {
		writeFileError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toAPIFile(attachment))
}

// GetFile GET /files/{fileId}/{filename}: the stored bytes. Authz is the
// owning page's readability.
func (s *Server) GetFile(w http.ResponseWriter, r *http.Request, fileId openapi_types.UUID, _ string) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	if s.deps.File == nil {
		httpx.WriteInternal(w)
		return
	}
	id, err := uuid.Parse(fileId.String())
	if err != nil {
		httpx.WriteNotFound(w)
		return
	}

	attachment, err := s.deps.File.Get(r.Context(), id)
	if err != nil {
		writeFileError(w, err)
		return
	}

	// The owning page decides access: a readable page serves its files.
	allowed, err := s.deps.File.CanDownload(r.Context(), u, attachment)
	if err != nil || !allowed {
		httpx.WriteNotFound(w)
		return
	}

	blob, err := s.deps.File.OpenBlob(r.Context(), attachment)
	if err != nil {
		httpx.WriteNotFound(w)
		return
	}
	defer func() { _ = blob.Close() }()

	// Headers per specs/api.md §2.5: images inline, everything else as an
	// attachment download; content is immutable (content-addressed).
	w.Header().Set("Content-Type", attachment.MimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	if strings.HasPrefix(attachment.MimeType, "image/") {
		w.Header().Set("Content-Disposition", "inline")
	} else {
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("Content-Length", strconv.FormatInt(attachment.SizeBytes, 10))

	if _, err := io.Copy(w, blob); err != nil {
		// Headers are already out; the connection just breaks.
		return
	}
}

// toAPIFile maps a stored attachment to the API representation.
func toAPIFile(a file.Attachment) openapi.File {
	return openapi.File{
		Id:        openapi_types.UUID(a.ID),
		Url:       "/api/v1/files/" + a.ID.String() + "/" + a.Filename,
		Filename:  a.Filename,
		MimeType:  a.MimeType,
		SizeBytes: int(a.SizeBytes),
	}
}

// writeFileError maps file-service errors to the envelope.
func writeFileError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, file.ErrNotFound):
		httpx.WriteNotFound(w)
	case errors.Is(err, file.ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, httpx.CodeForbidden,
			"The page is not editable by you.", nil)
	case errors.Is(err, file.ErrDeniedType):
		httpx.WriteError(w, http.StatusUnsupportedMediaType, httpx.CodeUnsupportedMediaType,
			"This file type cannot be uploaded.", nil)
	case errors.Is(err, file.ErrTooLarge):
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, httpx.CodePayloadTooLarge,
			"The upload is too large.", nil)
	default:
		httpx.WriteInternal(w)
	}
}
