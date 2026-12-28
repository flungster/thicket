// pdf.go — the single-page PDF export (specs/markdown.md §5.1, plan
// M6-T03): the api converts the page's Thicket extensions to Pandoc
// Markdown, sends the document with its attachments to the export sidecar
// over HTTP (ADR-0012) and stores the PDF it answers with. PDF is offered
// only when THICKET_EXPORT_URL is set and the sidecar answers its healthz
// probe (API§2.10). A collection page carries its title, body and a plain
// list of its rows, as when published (COL§10, Q-034).

package transfer

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
)

const (
	// sidecarTimeout outlasts the sidecar's own conversion timeout
	// (THICKET_EXPORT_TIMEOUT_SECONDS, default 120 s, CFG§1.3).
	sidecarTimeout = 130 * time.Second
	// healthTimeout bounds the availability probe of GET /exports/formats.
	healthTimeout = 3 * time.Second
	// healthCache is how long one probe result stands before the next
	// formats request probes again.
	healthCache = 30 * time.Second
)

// pdfHealth caches the sidecar's availability so a burst of formats requests
// does not probe on every call.
type pdfHealth struct {
	mu        sync.Mutex
	healthy   bool
	checkedAt time.Time
}

// ExportPDF writes the PDF of one page and returns its path. The conversion
// runs on the sidecar at e.exportURL.
func (e *Exporter) ExportPDF(ctx context.Context, opts Options) (string, error) {
	q := db.New(e.pool)
	page, err := q.ExportPage(ctx, pgutil.UUID(opts.PageID))
	if err != nil {
		return "", fmt.Errorf("export page %s: %w", opts.PageID, err)
	}

	assets := newPDFAssets()
	title := page.Title
	if strings.TrimSpace(title) == "" {
		title = "Untitled"
	}
	var doc strings.Builder
	doc.WriteString("# " + title + "\n\n")
	exported := map[uuid.UUID]bool{pgutil.FromUUID(page.SpaceID): true} // R7-F02
	doc.WriteString(toPandocMarkdown(page.ContentMd, e.baseURL, e.assetSink(ctx, opts.Requester, exported, assets)))

	var rows []treeRow
	if page.IsCollection.Valid && page.IsCollection.Bool {
		rows, err = e.collectionRows(ctx, q, page.SpaceID, page.ID)
		if err != nil {
			return "", err
		}
		if len(rows) > 0 {
			doc.WriteString("\n## Rows\n\n")
			for _, row := range rows {
				doc.WriteString("- " + row.Title + "\n")
			}
		}
	}

	pdf, err := e.convertViaSidecar(ctx, doc.String(), assets.files)
	if err != nil {
		return "", err
	}

	name := SanitizeName(page.Title)
	if err := os.MkdirAll(opts.OutDir, 0o750); err != nil {
		return "", fmt.Errorf("create export dir: %w", err)
	}
	out := filepath.Join(opts.OutDir, name+".pdf")
	if err := os.WriteFile(out, pdf, 0o600); err != nil {
		return "", fmt.Errorf("write export pdf: %w", err)
	}
	return out, nil
}

// convertViaSidecar POSTs the document and its assets to the sidecar's
// /convert endpoint and returns the PDF it answers with.
func (e *Exporter) convertViaSidecar(ctx context.Context, markdown string, assets map[string][]byte) ([]byte, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("markdown", "document.md")
	if err != nil {
		return nil, fmt.Errorf("export pdf: %w", err)
	}
	if _, err := part.Write([]byte(markdown)); err != nil {
		return nil, fmt.Errorf("export pdf: %w", err)
	}
	for name, data := range assets {
		part, err := mw.CreateFormFile("asset", name)
		if err != nil {
			return nil, fmt.Errorf("export pdf: %w", err)
		}
		if _, err := part.Write(data); err != nil {
			return nil, fmt.Errorf("export pdf: %w", err)
		}
	}
	if err := mw.Close(); err != nil {
		return nil, fmt.Errorf("export pdf: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(e.exportURL, "/")+"/convert?to=pdf", &body)
	if err != nil {
		return nil, fmt.Errorf("export pdf: %w", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	client := &http.Client{Timeout: sidecarTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("export sidecar: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("export sidecar: status %d", resp.StatusCode)
	}
	pdf, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, fmt.Errorf("read export pdf: %w", err)
	}
	return pdf, nil
}

// PDFConfigured reports whether THICKET_EXPORT_URL is set.
func (e *Exporter) PDFConfigured() bool { return e.exportURL != "" }

// PDFHealthy reports whether the sidecar answers its healthz probe. The
// result is cached for healthCache; without a configured URL it is false.
func (e *Exporter) PDFHealthy(ctx context.Context) bool {
	if e.exportURL == "" {
		return false
	}
	e.health.mu.Lock()
	defer e.health.mu.Unlock()
	if time.Since(e.health.checkedAt) < healthCache {
		return e.health.healthy
	}
	e.health.checkedAt = time.Now()

	probe, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(e.exportURL, "/")+"/healthz", nil)
	if err != nil {
		e.health.healthy = false
		return false
	}
	client := &http.Client{Timeout: healthTimeout}
	resp, err := client.Do(probe)
	if err != nil {
		e.health.healthy = false
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	e.health.healthy = resp.StatusCode == http.StatusOK
	return e.health.healthy
}

// pdfAssets collects the attachments the sidecar needs, deduplicating by
// attachment id: two references to one file stage one asset.
type pdfAssets struct {
	files map[string][]byte
	byID  map[string]string // attachment id -> staged file name
}

func newPDFAssets() *pdfAssets {
	return &pdfAssets{files: map[string][]byte{}, byID: map[string]string{}}
}

// sink returns the assetSink the URL rewrite uses: it stages the blob once
// per attachment id and returns the name to reference. The access filter of
// R7-F02 applies: an attachment outside exportedSpaces that requester cannot
// read is refused like a missing blob.
func (e *Exporter) assetSink(ctx context.Context, requester auth.User, exportedSpaces map[uuid.UUID]bool, assets *pdfAssets) assetSink {
	// The URL's display name is not used: the asset is named after its id.
	return func(id string, _ string) (string, bool) {
		if name, ok := assets.byID[id]; ok {
			return name, true
		}
		parsed, err := uuid.Parse(id)
		if err != nil {
			return "", false
		}
		q := db.New(e.pool)
		rows, err := q.ExportAttachments(ctx, []pgtype.UUID{pgutil.UUID(parsed)})
		if err != nil || len(rows) == 0 {
			return "", false
		}
		rows, err = allowedAttachments(ctx, q, requester, exportedSpaces, rows)
		if err != nil || len(rows) == 0 {
			return "", false // refused behaves like a missing blob: the URL stays
		}
		row := rows[0]
		rc, err := e.store.Open(ctx, row.StorageKey)
		if err != nil {
			return "", false
		}
		defer func() { _ = rc.Close() }()
		data, err := io.ReadAll(rc)
		if err != nil {
			return "", false
		}
		name := stageName(id, row.Filename)
		assets.files[name] = data
		assets.byID[id] = name
		return name, true
	}
}

// stageName gives the asset its file name in the sidecar: always
// <attachment id><extension> (R7-F10). The extension comes from the stored
// file name, lower-cased and kept only if it is letters and digits. The id is
// unique per attachment, so two blobs with the same file name never overwrite
// each other.
func stageName(id, stored string) string {
	name := id
	base := filepath.Base(stored)
	if dot := strings.LastIndex(base, "."); dot > 0 && assetExtRe.MatchString(base[dot+1:]) {
		name += strings.ToLower(base[dot:]) // the dot and everything after it
	}
	return name
}

// assetExtRe is a file extension made of letters and digits only.
var assetExtRe = regexp.MustCompile(`^[A-Za-z0-9]+$`)
