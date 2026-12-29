// convert.go — POST /convert?to=pdf: a multipart body with the Markdown
// document in the "markdown" part and zero or more asset parts (their file
// names the document may reference relatively). The parts land in a fresh
// temp directory and pandoc renders it to PDF there; the PDF answers the
// request and the directory goes with it.

package main

import (
	"context"
	_ "embed" // sanitize.lua is compiled into the binary, not read from disk at runtime
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// maxBodyBytes caps the whole request body. A PDF's worth of images in one
// page is far below this; the cap keeps a stray upload from filling the disk.
const maxBodyBytes = 512 << 20 // 512 MiB

// maxPartNameBytes caps one part's file name.
const maxPartNameBytes = 255

// filterLua is the pandoc Lua filter (R7-F03, decision 2): it lets only
// plain file-name images through and drops raw blocks, attributes, metadata
// and citations, so no Typst code comes from the document. It is embedded so an
// uploaded part can never replace it; writeFilterFile installs it in a
// private directory outside the staged parts.
//
//go:embed sanitize.lua
var filterLua []byte

// badRequestError marks the client's fault; everything else is the
// server's, the conversion's or pandoc's.
type badRequestError struct{ msg string }

func (e *badRequestError) Error() string { return e.msg }

type convertHandler struct {
	timeout    time.Duration
	filterPath string // sanitize.lua installed outside the staged directory
}

// writeFilterFile installs filterLua in a fresh 0700 temp directory and
// returns the file path; request parts land in other directories, so they
// cannot overwrite it. The directory lives for the process; cleanup is not
// worth a race at shutdown.
func writeFilterFile() (string, error) {
	dir, err := os.MkdirTemp("", "thicket-export-filter-") // 0700
	if err != nil {
		return "", fmt.Errorf("filter dir: %w", err)
	}
	path := filepath.Join(dir, "sanitize.lua")
	if err := os.WriteFile(path, filterLua, 0o400); err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("write filter: %w", err)
	}
	return path, nil
}

func (h *convertHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("to") != "pdf" {
		http.Error(w, "only to=pdf is supported", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)

	contentType := r.Header.Get("Content-Type")
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "multipart/form-data" {
		http.Error(w, "a multipart/form-data body is required", http.StatusUnsupportedMediaType)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	dir, err := h.stage(ctx, r, params["boundary"])
	defer func() { _ = os.RemoveAll(dir) }()
	if err != nil {
		var bad *badRequestError
		if errors.As(err, &bad) {
			http.Error(w, bad.msg, http.StatusBadRequest)
			return
		}
		http.Error(w, "the upload could not be read", http.StatusInternalServerError)
		return
	}

	pdf, err := h.pandoc(ctx, dir)
	if err != nil {
		var execErr *exec.Error
		switch {
		case errors.As(err, &execErr):
			http.Error(w, "pandoc is not installed", http.StatusServiceUnavailable)
		case ctx.Err() != nil:
			http.Error(w, "the conversion timed out", http.StatusGatewayTimeout)
		default:
			http.Error(w, "the conversion failed", http.StatusBadGateway)
		}
		return
	}
	defer func() { _ = pdf.Close() }()

	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="export.pdf"`)
	if _, err := io.Copy(w, pdf); err != nil {
		slog.Warn("write pdf", "err", err)
	}
}

// stage writes the request's parts into a fresh temp directory and returns
// it: the "markdown" part becomes document.md, every other part a file of
// its own (its basename only — no part may write outside the directory).
func (h *convertHandler) stage(ctx context.Context, r *http.Request, boundary string) (string, error) {
	dir, err := os.MkdirTemp("", "thicket-export-")
	if err != nil {
		return "", fmt.Errorf("temp dir: %w", err)
	}

	reader := multipart.NewReader(r.Body, boundary)
	sawMarkdown := false
	for {
		if err := ctx.Err(); err != nil {
			return dir, err
		}
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return dir, err
		}
		name, err := partName(part)
		if err != nil {
			_ = part.Close()
			return dir, err
		}
		if part.FormName() == "markdown" {
			if sawMarkdown {
				_ = part.Close()
				return dir, &badRequestError{msg: "the markdown part appears twice"}
			}
			sawMarkdown = true
			name = "document.md"
		}
		if err := writePart(dir, name, part); err != nil {
			return dir, err
		}
	}
	if !sawMarkdown {
		return dir, &badRequestError{msg: "the markdown part is required"}
	}
	return dir, nil
}

func partName(part *multipart.Part) (string, error) {
	name := filepath.Base(part.FileName())
	if name == "." || name == string(filepath.Separator) || name == "" || len(name) > maxPartNameBytes {
		return "", &badRequestError{msg: fmt.Sprintf("bad part name %q", part.FileName())}
	}
	return name, nil
}

func writePart(dir, name string, part *multipart.Part) error {
	dst, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		_ = part.Close()
		return fmt.Errorf("write %s: %w", name, err)
	}
	_, copyErr := io.Copy(dst, part)
	closeErr := dst.Close()
	partErr := part.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return partErr
}

// pandoc runs pandoc over the staged directory and opens the PDF it wrote.
// The Markdown input is restricted (R7-F03): no raw attributes, TeX or HTML
// blocks and no YAML metadata; sanitize.lua removes what the flags leave.
func (h *convertHandler) pandoc(ctx context.Context, dir string) (*os.File, error) {
	args := []string{
		"--pdf-engine=typst",
		// Raw blocks are out (R7-F03). The flags do not cover attributes such
		// as typst:text:fill, which pandoc copies into the Typst source as
		// code: the filter below removes those and is required.
		"-f", "markdown-raw_attribute-raw_tex-raw_html-yaml_metadata_block",
		"-t", "pdf",
	}
	if h.filterPath != "" {
		args = append(args, "--lua-filter", h.filterPath)
	}
	args = append(args,
		"--out", filepath.Join(dir, "document.pdf"),
		filepath.Join(dir, "document.md"),
	)
	cmd := exec.CommandContext(ctx, "pandoc", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		// Typst and pandoc never need the network; HOME inside the temp
		// directory keeps the tool cache out of the shared one.
		"HOME="+dir,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		slog.Warn("pandoc failed", "err", err, "output", strings.Join(tailLines(string(out), 5), " | "))
		return nil, err
	}
	return os.Open(filepath.Join(dir, "document.pdf"))
}

// tailLines returns at most the last n non-empty lines, for the log.
func tailLines(s string, n int) []string {
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}
