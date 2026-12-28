package httpx

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
)

// MaxTextPart bounds a multipart part that carries a text field.
const MaxTextPart = 4096

// Part is one part of a multipart upload.
type Part struct {
	FileName string
	Data     []byte
}

// Text is the part as a trimmed text field.
func (p Part) Text() string { return strings.TrimSpace(string(p.Data)) }

// ReadParts reads the parts named in limits into memory, in whatever order they
// come, and skips all others; limits gives each one's size in bytes. The first
// part of a name wins, and a part that did not come is missing from the result.
// Its errors are ready to return: 413 for an upload over a limit, 400 for a
// malformed one.
func ReadParts(body *multipart.Reader, limits map[string]int64) (map[string]Part, error) {
	parts := map[string]Part{}
	for {
		part, err := body.NextPart()
		if errors.Is(err, io.EOF) {
			return parts, nil
		}
		if err != nil {
			return nil, partError(err)
		}
		name := part.FormName()
		limit, wanted := limits[name]
		if _, seen := parts[name]; !wanted || seen {
			continue // NextPart discards what is left of it
		}
		data, err := io.ReadAll(io.LimitReader(part, limit+1))
		if err != nil {
			return nil, partError(err)
		}
		if int64(len(data)) > limit {
			return nil, ErrUploadTooLarge
		}
		parts[name] = Part{FileName: part.FileName(), Data: data}
	}
}

// partError tells an upload that hit the router's body cap from a malformed one.
func partError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return ErrUploadTooLarge
	}
	return ValidationError(map[string]string{"body": "malformed multipart upload"})
}
