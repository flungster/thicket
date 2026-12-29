// html.go — the single-page HTML export (specs/markdown.md §5.1, M6-T02):
// one self-contained file per page — inline CSS, every image as a data URI,
// attachment links pointing back at the instance. A collection page carries
// its title, body and a plain list of its rows, as when published (COL§10).

package transfer

import (
	"context"
	"encoding/base64"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/render"
)

// maxHTMLRows caps the plain row list of a collection export (COL§10, the
// same bound as the published page and the tree).
const maxHTMLRows = 1000

const fileURLPrefix = "/api/v1/files/"

var (
	// imgSrcRe matches an image whose source is an attachment, with or
	// without a filename suffix (/api/v1/files/<id>/name.png).
	imgSrcRe = regexp.MustCompile(`<img src="/api/v1/files/([0-9a-fA-F-]{36})[^"]*"`)
	// fileURLRe matches any remaining attachment URL (a plain link).
	fileURLRe = regexp.MustCompile(fileURLPrefix + `[0-9a-fA-F-]{36}`)
	// imgTagRe matches one rendered image tag (R7-F17 filters it by source).
	imgTagRe = regexp.MustCompile(`<img\b[^>]*?>`)
	// imgSrcAttrRe and imgAltAttrRe pull the attribute values of one tag.
	imgSrcAttrRe = regexp.MustCompile(`src="([^"]*)"`)
	imgAltAttrRe = regexp.MustCompile(`alt="([^"]*)"`)
)

// ExportHTML writes the self-contained HTML file of one page and returns its
// path. HTML covers a single page (specs/api.md §2.10).
func (e *Exporter) ExportHTML(ctx context.Context, opts Options) (string, error) {
	q := db.New(e.pool)
	page, err := q.ExportPage(ctx, pgutil.UUID(opts.PageID))
	if err != nil {
		return "", fmt.Errorf("export page %s: %w", opts.PageID, err)
	}

	// No share context: page links keep their text without an href, embeds
	// render as the unavailable placeholder (MD§3.2, §5.1). A PAGE export
	// exports only its own space (R7-F02).
	rendered, err := render.HTML(ctx, page.ContentMd, render.Options{})
	if err != nil {
		return "", fmt.Errorf("render page %s: %w", opts.PageID, err)
	}
	exported := map[uuid.UUID]bool{pgutil.FromUUID(page.SpaceID): true}
	content := template.HTML(e.selfContain(ctx, opts.Requester, exported, []byte(rendered)))

	var rows []treeRow
	if page.IsCollection.Valid && page.IsCollection.Bool {
		rows, err = e.collectionRows(ctx, q, page.SpaceID, page.ID)
		if err != nil {
			return "", err
		}
	}

	title := page.Title
	if strings.TrimSpace(title) == "" {
		title = "Untitled"
	}
	var doc strings.Builder
	err = exportTemplate.Execute(&doc, struct {
		Title   string
		Content template.HTML
		Rows    []treeRow
		CSS     template.CSS
	}{
		Title:   title,
		Content: content,
		Rows:    rows,
		CSS:     template.CSS(exportCSS + render.ChromaCSS()),
	})
	if err != nil {
		return "", fmt.Errorf("compose export html: %w", err)
	}

	name := SanitizeName(page.Title)
	if err := os.MkdirAll(opts.OutDir, 0o750); err != nil {
		return "", fmt.Errorf("create export dir: %w", err)
	}
	out := filepath.Join(opts.OutDir, name+".html")
	if err := os.WriteFile(out, []byte(doc.String()), 0o600); err != nil {
		return "", fmt.Errorf("write export html: %w", err)
	}
	return out, nil
}

// selfContain rewrites the attachment URLs of the rendered HTML (MD§5.1):
// image sources become data URIs from the blob store, and every other link
// points at the instance, where it still needs a sign-in. A blob that is
// gone — or refused by the requester's access check (R7-F02) — leaves its
// URL as it was; one missing image should not lose the page. Remote http(s)
// images are never fetched (that would be server-side request forgery,
// R7-F17): each becomes a link to its URL with the alt text.
func (e *Exporter) selfContain(ctx context.Context, requester auth.User, exportedSpaces map[uuid.UUID]bool, content []byte) []byte {
	out := imgSrcRe.ReplaceAllFunc(content, func(match []byte) []byte {
		id := imgSrcRe.FindSubmatch(match)[1]
		uri, ok := e.dataURI(ctx, requester, exportedSpaces, string(id))
		if !ok {
			return match
		}
		return []byte(`<img src="` + uri + `"`)
	})

	// R7-F17: drop remote images from the file; keep a link in their place.
	out = imgTagRe.ReplaceAllFunc(out, func(match []byte) []byte {
		src := imgSrcAttrRe.FindSubmatch(match)
		if src == nil || len(src[1]) == 0 {
			return match
		}
		url := string(src[1]) // attribute-escaped already; safe inside href="…"
		if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
			return match // attachments (now data URIs) and other schemes stay
		}
		label := url // the URL is a fine fallback link text
		if alt := imgAltAttrRe.FindSubmatch(match); alt != nil && strings.TrimSpace(string(alt[1])) != "" {
			label = string(alt[1]) // escaped for an attribute; entities read alike in text
		}
		return []byte(`<a href="` + url + `">` + label + `</a>`)
	})

	if e.baseURL == "" {
		return out
	}
	return fileURLRe.ReplaceAllFunc(out, func(match []byte) []byte {
		return []byte(e.baseURL + string(match))
	})
}

// dataURI reads the attachment's blob and encodes it as a data: URL. It
// applies the export access filter (R7-F02): an attachment outside
// exportedSpaces that requester cannot read is refused like a missing one.
func (e *Exporter) dataURI(ctx context.Context, requester auth.User, exportedSpaces map[uuid.UUID]bool, id string) (string, bool) {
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
	return "data:" + row.MimeType + ";base64," + base64.StdEncoding.EncodeToString(data), true
}

// treeRow is one entry of a collection's plain row list.
type treeRow struct {
	Href  string
	Title string
}

// collectionRows lists the collection's rows plainly (COL§10): the first
// 1,000 children as links to the instance, no columns or values.
func (e *Exporter) collectionRows(ctx context.Context, q *db.Queries, spaceID, pageID pgtype.UUID) ([]treeRow, error) {
	children, err := q.ListChildren(ctx, db.ListChildrenParams{
		SpaceID:  spaceID,
		ParentID: pageID,
	})
	if err != nil {
		return nil, fmt.Errorf("list collection rows: %w", err)
	}
	rows := make([]treeRow, 0, len(children))
	for i, child := range children {
		if i >= maxHTMLRows {
			break
		}
		rows = append(rows, treeRow{
			Href:  e.baseURL + "/p/" + pgutil.FromUUID(child.ID).String(),
			Title: child.Title,
		})
	}
	return rows, nil
}

var exportTemplate = template.Must(template.New("export").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{ .Title }}</title>
<style>{{ .CSS }}</style>
</head>
<body>
<main>
<h1>{{ .Title }}</h1>
{{ .Content }}
{{ if .Rows }}
<h2>Rows</h2>
<ul>
{{- range .Rows }}
<li><a href="{{ .Href }}">{{ .Title }}</a></li>
{{- end }}
</ul>
{{ end }}
</main>
</body>
</html>
`))

// exportCSS is the styling of the exported file: plain, readable and
// print-friendly, with no external asset (MD§5.1). The Chroma classes of
// render.ChromaCSS come after it and win on code colors.
const exportCSS = `body{margin:0 auto;max-width:760px;padding:2rem 1rem;font:16px/1.6 system-ui,-apple-system,sans-serif;color:#1f2328;background:#fff}
h1,h2,h3,h4{line-height:1.3}
a{color:#0969da}
img{max-width:100%}
pre{padding:.75rem 1rem;overflow-x:auto;border-radius:6px;background:#f6f8fa}
code{font-family:ui-monospace,SFMono-Regular,monospace;font-size:.9em}
table{border-collapse:collapse}
th,td{border:1px solid #d0d7de;padding:.25rem .5rem}
blockquote{margin:0;padding-left:1rem;border-left:3px solid #d0d7de;color:#59636e}
.wikilink{text-decoration:none}
.wikilink-missing{color:#b35900}
.embed-placeholder{color:#59636e;font-style:italic}
@media print{body{max-width:none;padding:0}pre{background:none;border:1px solid #d0d7de}}
`
