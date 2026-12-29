// export.go — the Markdown ZIP writer (specs/markdown.md §6). It collects
// the content of one export scope, lays it out as space folders with page
// files and a shared _attachments directory, and streams the result into a
// ZIP under the output directory. The EXPORT job (M6-T01c) calls
// ExportMarkdown with the job's directory as OutDir.

package transfer

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Options is one Markdown ZIP export request. Requester carries the user who
// asked for it so attachments outside the exported spaces can be checked; a
// zero user (the scheduler's run) relies on the space set alone.
type Options struct {
	Scope     ref.ExportScope
	PageID    uuid.UUID // required for PAGE and PAGE_TREE
	SpaceID   uuid.UUID // required for SPACE
	Name      string    // root folder in the ZIP; empty means "export"
	LinkStyle LinkStyle
	Requester auth.User // R7-F02: the export requester (zero for scheduled runs)
	OutDir    string    // the ZIP lands at <OutDir>/<name>.zip
}

// Exporter writes exports: it reads through sqlc and copies attachment bytes
// through the shared BlobStore. baseURL is the instance's public URL
// (THICKET_BASE_URL); it prefixes the attachment and row links of an HTML
// export, which stay links to the instance (MD§5.1). Empty is fine: those
// links are then plain paths.
type Exporter struct {
	pool      *pgxpool.Pool
	store     file.BlobStore
	baseURL   string
	exportURL string // THICKET_EXPORT_URL: the PDF sidecar (empty: no PDF)
	health    pdfHealth
}

// New returns an Exporter reading from pool, copying blobs via store, and
// linking exported HTML back to the instance at baseURL. exportURL is the
// PDF sidecar's base URL (THICKET_EXPORT_URL); empty means PDF export is
// not offered.
func New(pool *pgxpool.Pool, store file.BlobStore, baseURL, exportURL string) *Exporter {
	return &Exporter{pool: pool, store: store, baseURL: baseURL, exportURL: exportURL}
}

// ExportMarkdown writes the ZIP and returns its path.
func (e *Exporter) ExportMarkdown(ctx context.Context, opts Options) (string, error) {
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		name = "export"
	}
	name = SanitizeName(name)

	q := db.New(e.pool)
	spaces, pages, err := e.collect(ctx, q, opts)
	if err != nil {
		return "", err
	}
	attachments, err := e.collectAttachments(ctx, q, opts.Requester, spaces, pages)
	if err != nil {
		return "", err
	}
	collections, err := e.collectCollections(ctx, q, pages)
	if err != nil {
		return "", err
	}

	trees, byID := e.layout(name, spaces, pages)

	if err := os.MkdirAll(opts.OutDir, 0o750); err != nil {
		return "", fmt.Errorf("create export dir: %w", err)
	}
	zipPath := filepath.Join(opts.OutDir, name+".zip")
	f, err := os.Create(zipPath)
	if err != nil {
		return "", fmt.Errorf("create export zip: %w", err)
	}
	defer func() { _ = f.Close() }()

	zw := zip.NewWriter(f)
	w := &writer{
		zw:          zw,
		modified:    time.Now(),
		rootName:    name,
		store:       e.store,
		byID:        byID,
		attachments: attachments,
		collections: collections,
		linkStyle:   opts.LinkStyle,
	}
	for _, t := range trees {
		description, icon := pgutil.TextPtr(t.space.Description), pgutil.TextPtr(t.space.Icon)
		spaceYAML, err := RenderSpaceYAML(t.space.Name, description, icon)
		if err != nil {
			return "", err
		}
		if err := w.put(path.Join(t.folder, "_space.yaml"), []byte(spaceYAML)); err != nil {
			return "", err
		}
		if err := w.nodes(ctx, t.roots); err != nil {
			return "", err
		}
	}
	if err := w.copyAttachments(ctx); err != nil {
		return "", err
	}
	if err := zw.Close(); err != nil {
		return "", fmt.Errorf("close export zip: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("close export file: %w", err)
	}
	return zipPath, nil
}

// node is one page with its export layout resolved.
type node struct {
	row      db.Page
	name     string // clash-free file/folder base name
	file     string // slash path of the .md file from the ZIP root
	dir      string // slash path of the directory the file sits in
	order    int    // 1-based place among the exported siblings
	children []*node
}

// spaceTree is one space folder with its page roots.
type spaceTree struct {
	space  db.Space
	folder string // e.g. "export/Homelab"
	roots  []*node
}

// layout builds the name and path assignment for every space and page, and
// indexes the pages by id for link resolution.
func (e *Exporter) layout(rootName string, spaces []db.Space, pages []db.Page) ([]spaceTree, map[string]*node) {
	root := NewNameAllocator(true)
	byParent := map[[16]byte][]db.Page{}
	spacePages := map[[16]byte][]db.Page{}
	for _, p := range pages {
		byParent[p.ParentID.Bytes] = append(byParent[p.ParentID.Bytes], p)
		spacePages[p.SpaceID.Bytes] = append(spacePages[p.SpaceID.Bytes], p)
	}
	for _, list := range byParent {
		sortPages(list)
	}
	for _, list := range spacePages {
		sortPages(list)
	}

	var trees []spaceTree
	byID := map[string]*node{}
	for _, space := range spaces {
		folder := path.Join(rootName, root.Allocate(SanitizeName(space.Name)))
		inSpace := spacePages[space.ID.Bytes]
		// Roots: pages of this space whose parent is absent from the export
		// (the top level, or the chosen page for PAGE and PAGE_TREE).
		present := make(map[[16]byte]bool, len(inSpace))
		for _, p := range inSpace {
			present[p.ID.Bytes] = true
		}
		var roots []db.Page
		for _, p := range inSpace {
			if !p.ParentID.Valid || !present[p.ParentID.Bytes] {
				roots = append(roots, p)
			}
		}
		trees = append(trees, spaceTree{
			space:  space,
			folder: folder,
			// Page roots are siblings of _space.yaml and _attachments, so
			// this level reserves the layout names (MD§6).
			roots: buildNodes(byParent, roots, folder, NewNameAllocator(true), byID),
		})
	}
	return trees, byID
}

func sortPages(pages []db.Page) {
	sort.SliceStable(pages, func(i, j int) bool {
		if pages[i].Position != pages[j].Position {
			return pages[i].Position < pages[j].Position
		}
		return bytes.Compare(pages[i].ID.Bytes[:], pages[j].ID.Bytes[:]) < 0
	})
}

// buildNodes turns root rows into the tree level by level, allocating clash-
// free names per sibling set and computing file paths. A page with children
// also owns the folder of the same name (MD§6); its own file stays in the
// parent's directory.
func buildNodes(byParent map[[16]byte][]db.Page, rows []db.Page, dir string, names *NameAllocator, byID map[string]*node) []*node {
	nodes := make([]*node, 0, len(rows))
	for i, row := range rows {
		n := &node{row: row, name: names.Allocate(SanitizeName(row.Title)), order: i + 1, dir: dir}
		n.file = path.Join(dir, n.name+".md")
		byID[pgutil.FromUUID(row.ID).String()] = n
		n.children = buildNodes(byParent, byParent[row.ID.Bytes],
			path.Join(dir, n.name), NewNameAllocator(false), byID)
		nodes = append(nodes, n)
	}
	return nodes
}

// collect loads the spaces and pages of the scope.
func (e *Exporter) collect(ctx context.Context, q *db.Queries, opts Options) ([]db.Space, []db.Page, error) {
	switch opts.Scope {
	case ref.ExportScopeWorkspace:
		spaces, err := q.ExportSpaces(ctx, nil)
		if err != nil {
			return nil, nil, fmt.Errorf("export spaces: %w", err)
		}
		pages, err := q.ExportPagesInSpaces(ctx, spaceIDs(spaces))
		if err != nil {
			return nil, nil, fmt.Errorf("export pages: %w", err)
		}
		return spaces, pages, nil
	case ref.ExportScopeSpace:
		spaceID := pgutil.UUID(opts.SpaceID)
		spaces, err := q.ExportSpaces(ctx, []pgtype.UUID{spaceID})
		if err != nil {
			return nil, nil, fmt.Errorf("export space: %w", err)
		}
		if len(spaces) == 0 {
			return nil, nil, fmt.Errorf("space %s not found", opts.SpaceID)
		}
		pages, err := q.ExportPagesInSpaces(ctx, []pgtype.UUID{spaceID})
		if err != nil {
			return nil, nil, fmt.Errorf("export pages: %w", err)
		}
		return spaces, pages, nil
	case ref.ExportScopePageTree:
		tree, err := q.ExportPageTree(ctx, pgutil.UUID(opts.PageID))
		if err != nil {
			return nil, nil, fmt.Errorf("export page tree: %w", err)
		}
		if len(tree) == 0 {
			return nil, nil, fmt.Errorf("page %s not found", opts.PageID)
		}
		space, err := q.GetSpace(ctx, tree[0].SpaceID)
		if err != nil {
			return nil, nil, fmt.Errorf("export space: %w", err)
		}
		return []db.Space{space}, tree, nil
	case ref.ExportScopePage:
		page, err := q.ExportPage(ctx, pgutil.UUID(opts.PageID))
		if err != nil {
			return nil, nil, fmt.Errorf("export page: %w", err)
		}
		space, err := q.GetSpace(ctx, page.SpaceID)
		if err != nil {
			return nil, nil, fmt.Errorf("export space: %w", err)
		}
		return []db.Space{space}, []db.Page{page}, nil
	default:
		return nil, nil, fmt.Errorf("unsupported export scope %q", opts.Scope)
	}
}

func spaceIDs(spaces []db.Space) []pgtype.UUID {
	ids := make([]pgtype.UUID, 0, len(spaces))
	for _, s := range spaces {
		ids = append(ids, s.ID)
	}
	return ids
}

type attachment struct {
	row       db.ExportAttachmentsRow
	entryName string // <fileId>-<filename>, MD§6
}

// collectAttachments loads the attachments the exported pages reference
// through /api/v1/files links, keeping only those allowed for this export.
func (e *Exporter) collectAttachments(ctx context.Context, q *db.Queries, requester auth.User, spaces []db.Space, pages []db.Page) (map[string]*attachment, error) {
	seen := map[string]bool{}
	var ids []pgtype.UUID
	for _, p := range pages {
		for _, m := range fileLinkRe.FindAllStringSubmatch(p.ContentMd, -1) {
			id, err := uuid.Parse(m[1])
			if err != nil {
				continue // not a UUID: not an attachment link
			}
			key := id.String()
			if !seen[key] {
				seen[key] = true
				ids = append(ids, pgutil.UUID(id))
			}
		}
	}
	out := map[string]*attachment{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.ExportAttachments(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("export attachments: %w", err)
	}
	exported := make(map[uuid.UUID]bool, len(spaces))
	for _, s := range spaces {
		exported[pgutil.FromUUID(s.ID)] = true
	}
	rows, err = allowedAttachments(ctx, q, requester, exported, rows)
	if err != nil {
		return nil, fmt.Errorf("filter attachments: %w", err)
	}
	for _, row := range rows {
		id := pgutil.FromUUID(row.ID).String()
		out[id] = &attachment{row: row, entryName: id + "-" + row.Filename}
	}
	return out, nil
}

// allowedAttachments keeps only the attachments this export may include
// (R7-F02, decision 1): those whose owning live page sits in one of the
// exported spaces or is readable by requester. A refused attachment behaves
// like a missing one; with no requester (scheduled exports) only the space
// set decides.
func allowedAttachments(ctx context.Context, q *db.Queries, requester auth.User, exportedSpaces map[uuid.UUID]bool, rows []db.ExportAttachmentsRow) ([]db.ExportAttachmentsRow, error) {
	var checker *authz.Checker
	if requester.ID != uuid.Nil {
		checker = authz.For(q, requester)
	}
	out := make([]db.ExportAttachmentsRow, 0, len(rows))
	for _, row := range rows {
		spaceID := pgutil.FromUUID(row.PageSpaceID)
		if exportedSpaces[spaceID] {
			out = append(out, row)
			continue
		}
		if checker != nil {
			ok, err := checker.CanReadSpace(ctx, spaceID)
			if err != nil {
				return nil, fmt.Errorf("check attachment access: %w", err)
			}
			if ok {
				out = append(out, row) // a refusal drops the attachment like absence does
			}
		}
	}
	return out, nil
}

// loadExportAttachment resolves one attachment URL for an export (R7-F02):
// it looks the row up, applies the requester's access filter and reads the
// blob. An unknown id, a refusal or an unreadable store all report false —
// they behave like a missing file.
func (e *Exporter) loadExportAttachment(ctx context.Context, requester auth.User, exportedSpaces map[uuid.UUID]bool, id string) (db.ExportAttachmentsRow, []byte, bool) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return db.ExportAttachmentsRow{}, nil, false
	}
	q := db.New(e.pool)
	rows, err := q.ExportAttachments(ctx, []pgtype.UUID{pgutil.UUID(parsed)})
	if err != nil || len(rows) == 0 {
		return db.ExportAttachmentsRow{}, nil, false
	}
	rows, err = allowedAttachments(ctx, q, requester, exportedSpaces, rows)
	if err != nil || len(rows) == 0 {
		return db.ExportAttachmentsRow{}, nil, false // a refusal drops the attachment like absence does
	}
	row := rows[0]
	rc, err := e.store.Open(ctx, row.StorageKey)
	if err != nil {
		return db.ExportAttachmentsRow{}, nil, false
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(rc)
	if err != nil {
		return db.ExportAttachmentsRow{}, nil, false
	}
	return row, data, true
}

// loadExportPage loads the single-page target of an HTML or PDF export and
// returns its R7-F02 space set (the page's own space only).
func (e *Exporter) loadExportPage(ctx context.Context, opts Options) (db.Page, map[uuid.UUID]bool, error) {
	page, err := db.New(e.pool).ExportPage(ctx, pgutil.UUID(opts.PageID))
	if err != nil {
		return db.Page{}, nil, fmt.Errorf("export page %s: %w", opts.PageID, err)
	}
	return page, map[uuid.UUID]bool{pgutil.FromUUID(page.SpaceID): true}, nil
}

// exportCollectionRows lists a collection page's rows for the plain list of
// an HTML or PDF export (COL§10); a page that is not a collection has none.
func (e *Exporter) exportCollectionRows(ctx context.Context, q *db.Queries, page db.Page) ([]treeRow, error) {
	if !page.IsCollection.Valid || !page.IsCollection.Bool {
		return nil, nil
	}
	rows, err := e.collectionRows(ctx, q, page.SpaceID, page.ID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// collectCollections loads the schema and views of the exported collection
// pages, keyed by page id.
func (e *Exporter) collectCollections(ctx context.Context, q *db.Queries, pages []db.Page) (map[string]*Collection, error) {
	out := map[string]*Collection{}
	var ids []pgtype.UUID
	for _, p := range pages {
		if p.IsCollection.Valid && p.IsCollection.Bool {
			ids = append(ids, p.ID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	schemas, err := q.ExportCollectionSchemas(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("export collection schemas: %w", err)
	}
	views, err := q.ExportCollectionViews(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("export collection views: %w", err)
	}

	schemaByPage := map[string][]byte{}
	for _, row := range schemas {
		schemaByPage[pgutil.FromUUID(row.PageID).String()] = row.Schema
	}
	viewsByPage := map[string][]collection.ExportedView{}
	for _, v := range views {
		pageID := pgutil.FromUUID(v.CollectionPageID).String()
		viewsByPage[pageID] = append(viewsByPage[pageID], collection.ExportedView{
			ID:         pgutil.FromUUID(v.ID).String(),
			Name:       v.Name,
			Type:       string(v.ViewTypeKey),
			Definition: v.Definition,
		})
	}
	for _, id := range ids {
		pageID := pgutil.FromUUID(id).String()
		out[pageID] = &Collection{Schema: schemaByPage[pageID], Views: viewsByPage[pageID]}
	}
	return out, nil
}

// writer streams ZIP entries and renders page files.
type writer struct {
	zw          *zip.Writer
	modified    time.Time
	rootName    string
	store       file.BlobStore
	byID        map[string]*node
	attachments map[string]*attachment
	collections map[string]*Collection
	linkStyle   LinkStyle
}

// nodes writes a tree parent-first.
func (w *writer) nodes(ctx context.Context, nodes []*node) error {
	for _, n := range nodes {
		if err := w.node(ctx, n); err != nil {
			return err
		}
	}
	return nil
}

func (w *writer) node(ctx context.Context, n *node) error {
	pageID := pgutil.FromUUID(n.row.ID).String()
	pf := PageFile{
		ID:             pageID,
		Title:          n.row.Title,
		Icon:           textOr(n.row.Icon),
		CreatedAt:      n.row.CreatedAt.Time,
		UpdatedAt:      n.row.UpdatedAt.Time,
		Order:          n.order,
		FileName:       n.name,
		FrontmatterRaw: n.row.FrontmatterRaw,
		ContentMd:      n.row.ContentMd,
		LinkStyle:      w.linkStyle,
		Collection:     w.collections[pageID],
		ResolvePage: func(targetID string) (string, bool) {
			target, ok := w.byID[targetID]
			if !ok {
				return "", false
			}
			return relPath(n.dir, target.file), true
		},
		ResolveAttachment: func(fileID string) (string, bool) {
			att, ok := w.attachments[fileID]
			if !ok {
				return "", false
			}
			return relPath(n.dir, path.Join(w.rootName, "_attachments", att.entryName)), true
		},
	}
	content, err := RenderPageFile(pf)
	if err != nil {
		return fmt.Errorf("render page %s: %w", pageID, err)
	}
	if err := w.put(n.file, []byte(content)); err != nil {
		return err
	}
	return w.nodes(ctx, n.children)
}

func (w *writer) put(name string, content []byte) error {
	hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
	hdr.Modified = w.modified
	bw, err := w.zw.CreateHeader(hdr)
	if err != nil {
		return fmt.Errorf("zip entry %s: %w", name, err)
	}
	if _, err := bw.Write(content); err != nil {
		return fmt.Errorf("write zip entry %s: %w", name, err)
	}
	return nil
}

// attachments copies every referenced attachment blob into the export's
// _attachments directory, in entry-name order.
func (w *writer) copyAttachments(ctx context.Context) error {
	ids := make([]string, 0, len(w.attachments))
	for id := range w.attachments {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		return w.attachments[ids[i]].entryName < w.attachments[ids[j]].entryName
	})
	for _, id := range ids {
		att := w.attachments[id]
		blob, err := w.store.Open(ctx, att.row.StorageKey)
		if err != nil {
			return fmt.Errorf("open attachment %s: %w", att.entryName, err)
		}
		hdr := &zip.FileHeader{Name: path.Join(w.rootName, "_attachments", att.entryName), Method: zip.Deflate}
		hdr.Modified = w.modified
		bw, err := w.zw.CreateHeader(hdr)
		if err != nil {
			_ = blob.Close()
			return fmt.Errorf("zip entry %s: %w", att.entryName, err)
		}
		if _, err := io.Copy(bw, blob); err != nil {
			_ = blob.Close()
			return fmt.Errorf("write zip entry %s: %w", att.entryName, err)
		}
		if err := blob.Close(); err != nil {
			return fmt.Errorf("close attachment %s: %w", att.entryName, err)
		}
	}
	return nil
}

// relPath returns toPath relative to the directory fromDir, slash-separated
// and not percent-encoded.
func relPath(fromDir, toPath string) string {
	from := strings.Split(strings.Trim(fromDir, "/"), "/")
	to := strings.Split(strings.Trim(toPath, "/"), "/")
	i := 0
	for i < len(from) && i < len(to) && from[i] == to[i] {
		i++
	}
	var out []string
	for range len(from) - i {
		out = append(out, "..")
	}
	out = append(out, to[i:]...)
	return strings.Join(out, "/")
}

// textOr renders a nullable text column as a Go string ("" = NULL).
func textOr(t pgtype.Text) string {
	if t.Valid {
		return t.String
	}
	return ""
}
