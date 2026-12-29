// importzip.go — the Thicket ZIP importer (MD§6, MD§7): the exact reverse of
// the Markdown ZIP export. Every page gets its new UUID up front, so the
// [[…|uuid]] links and embeds can be rewritten before the insert; the pages
// are written in one transaction (inserts, then the link and tag
// reconciliation of the whole archive) and the archive's titles, order and
// timestamps are restored. A bad file does not stop the import — it is
// listed in the report — but a broken archive imports nothing (MD§7.1).

package transfer

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.yaml.in/yaml/v4"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/frontmatter"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"
)

// The reserved entry names of the export layout (MD§6).
const (
	spaceMetaName    = "_space.yaml"
	attachmentsDir   = "_attachments"
	thicketFrontKey  = "thicket:"
	pageFileExt      = ".md"
	clashSuffixSpace = " (%d)"
)

// ImportReport is jobs.result of a Thicket ZIP import (MD§7.1).
type ImportReport struct {
	Pages           int           `json:"pages"`
	Spaces          []string      `json:"spaces,omitempty"` // the recreated space names
	Attachments     int           `json:"attachments,omitempty"`
	Issues          []ImportIssue `json:"issues,omitempty"` // bad files, listed not fatal
	LinksResolved   int           `json:"linksResolved"`    // page links rewritten to pages of this import
	LinksUnresolved int           `json:"linksUnresolved"`  // page links left as they are (outside, unknown)
}

// ImportIssue is one bad file of an import that still ran (MD§7.1).
type ImportIssue struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

// linkCounts is the resolved/unresolved page-link tally of one rewrite pass.
type linkCounts struct {
	resolved   int
	unresolved int
}

func (c *linkCounts) add(other linkCounts) {
	c.resolved += other.resolved
	c.unresolved += other.unresolved
}

// importSpace is one space folder of the archive.
type importSpace struct {
	name        string // from _space.yaml, else the folder name
	description string
	icon        string
	pages       []*pageTree
	hasMeta     bool   // the folder carried a readable _space.yaml (MD§6)
	file        string // the archive path of _space.yaml, else the folder, for the report
}

// pageTree is one page file: its metadata from the thicket: block and the
// nesting the folder path gives it.
type pageTree struct {
	file     string // the archive path, for the report
	title    string
	icon     string
	fmRaw    string // the user's front-matter text, byte-identical above the block
	body     string
	order    int
	oldID    string
	newID    uuid.UUID
	created  time.Time
	updated  time.Time
	children []*pageTree

	// A collection page carries its exported schema and views (MD§6); the
	// views get their new ids before the insert.
	collectionSchema json.RawMessage
	collectionViews  []importedView
}

// importedView is one view of a collection page of the archive: its old id
// and the view with the id the importer assigned.
type importedView struct {
	oldID string
	view  collection.ImportedView
}

// thicketMeta is the thicket: block of a page file (MD§6). The collection
// key lands as the raw node for collection.ParseCollection.
type thicketMeta struct {
	ID        string  `yaml:"id"`
	Icon      string  `yaml:"icon"`
	CreatedAt string  `yaml:"createdAt"`
	UpdatedAt string  `yaml:"updatedAt"`
	Order     int     `yaml:"order"`
	Title     *string `yaml:"title"`
	// A value node: yaml/v4 does not decode *yaml.Node fields.
	Collection yaml.Node `yaml:"collection"`
}

// importThicketZip runs one THICKET ZIP import: the parsed archive is placed
// per MD§7.1 (into the chosen space or parent, or into spaces recreated from
// the archive for an admin) and written in one transaction — every page
// insert, then the link and tag reconciliation of the whole archive, so
// links resolve against pages later in the archive too. Any failure imports
// nothing.
func (s *Service) importThicketZip(ctx context.Context, zr *zip.Reader, p zipImportPayload) (ImportReport, error) {
	actor, err := s.importActor(ctx, p.UserID)
	if err != nil {
		return ImportReport{}, err
	}

	spaces, report := parseThicketZip(zr)
	if len(spaces) == 0 {
		return ImportReport{}, errors.New("the archive has no space folders")
	}

	// Every page id is known before the first insert: build the old→new map
	// over the whole archive, then rewrite links and embeds against it (MD§7).
	ids, pageByFile := buildImportMaps(spaces) // R7-F08 needs the file paths too
	counts := rewriteArchiveLinks(spaces, ids, pageByFile)
	report.LinksResolved = counts.resolved // API§2.10 (R7-F15)
	report.LinksUnresolved = counts.unresolved

	// The views of a collection get their new ids before the insert too, so
	// the thicket-view blocks can be remapped now (MD§6); the restore runs
	// inside the write.
	viewIDs := assignImportViewIDs(spaces)
	for _, sp := range spaces {
		forEachPageTree(sp.pages, func(pg *pageTree) { // R7-F25: the shared walk
			pg.body = rewriteImportViewBlocks(pg.body, ids, viewIDs)
		})
	}

	// Attachments: validate the entries against the caps, assign ids and
	// rewrite the links before the insert (MD§6, MD§7.1); the uploads run
	// inside the write.
	attTasks, attIssues := s.planImportAttachments(zr, spaces)
	report.Issues = append(report.Issues, attIssues...)

	placements, err := s.planImportPlacements(ctx, actor, p, spaces, &report)
	if err != nil {
		return ImportReport{}, err
	}

	pages, err := s.writeImport(ctx, actor, placements, attTasks)
	if err != nil {
		return ImportReport{}, err
	}
	report.Pages = pages
	report.Attachments = len(attTasks)
	cleanIssueFiles(&report) // R7-F36: the report must survive jsonb
	return report, nil
}

// buildImportMaps indexes every imported page by its old id and — for the
// R7-F08 relative-link pass — by its archive path. Only pages that came from
// an export carry the old id; all of them have a path.
func buildImportMaps(spaces []*importSpace) (ids map[string]uuid.UUID, pageByFile map[string]*pageTree) {
	ids = map[string]uuid.UUID{}
	pageByFile = map[string]*pageTree{}
	for _, sp := range spaces {
		forEachPageTree(sp.pages, func(pg *pageTree) { // R7-F25: the shared walk
			if pg.oldID != "" {
				ids[pg.oldID] = pg.newID
			}
			pageByFile[pg.file] = pg
		})
	}
	return ids, pageByFile
}

// rewriteArchiveLinks rewrites the wiki links and embeds of every imported
// page against the whole-archive map (MD§7): [Title](rel/path.md) links are
// resolved back to pages (R7-F08), and the page-link properties live in the
// front-matter too (R7-F07). It counts resolved and unresolved links for the
// report (API§2.10, R7-F15).
func rewriteArchiveLinks(spaces []*importSpace, ids map[string]uuid.UUID, pageByFile map[string]*pageTree) linkCounts {
	var counts linkCounts // API§2.10 (R7-F15): the report carries both numbers
	for _, sp := range spaces {
		forEachPageTree(sp.pages, func(pg *pageTree) { // R7-F25: the shared walk
			if pg.oldID != "" {
				var c linkCounts
				pg.body, c = rewriteImportLinks(pg.body, ids)
				counts.add(c)
				// R7-F08: RELATIVE exports carry [Title](rel/path.md) links.
				pg.body, c = rewriteRelativePageLinks(pg, pageByFile)
				counts.add(c)
				// R7-F07: page-link properties live in the front-matter too.
				pg.fmRaw, c = rewriteImportLinks(pg.fmRaw, ids)
				counts.add(c)
			}
		})
	}
	return counts
}

// assignImportViewIDs gives every imported collection view its new id before
// the insert, so thicket-view blocks can be remapped in place (MD§6); it
// returns the old→new map for that rewrite. The restore itself runs inside
// writeImport's transaction.
func assignImportViewIDs(spaces []*importSpace) map[string]uuid.UUID {
	viewIDs := map[string]uuid.UUID{}
	for _, sp := range spaces {
		forEachPageTree(sp.pages, func(pg *pageTree) { // R7-F25: the shared walk
			for i := range pg.collectionViews {
				id, err := uuid.NewV7()
				if err != nil {
					continue
				}
				pg.collectionViews[i].view.ID = id
				viewIDs[pg.collectionViews[i].oldID] = id
			}
		})
	}
	return viewIDs
}

// planImportPlacements decides where the imported spaces land (MD§7.1):
// under a chosen target — directly for one space folder, wrapped in one
// top-level page per space otherwise — or recreated as PRIVATE spaces owned
// by the importer when no target was given. The report's space list is filled
// for recreated spaces; their rows are created inside writeImport.
func (s *Service) planImportPlacements(ctx context.Context, actor auth.User, p zipImportPayload, spaces []*importSpace, report *ImportReport) ([]*importPlacement, error) {
	var placements []*importPlacement
	switch {
	case p.SpaceID.Valid || p.ParentID.Valid:
		spaceID, parentID, err := s.resolveImportTarget(ctx, p)
		if err != nil {
			return nil, err
		}
		if len(spaces) == 1 {
			// One space folder lands its pages directly under the target.
			placements = append(placements, &importPlacement{
				spaceID: spaceID, parentID: parentID, pages: spaces[0].pages,
			})
		} else {
			// Several make one top-level page per space, titled after it.
			for _, sp := range spaces {
				wrapperID, err := uuid.NewV7()
				if err != nil {
					return nil, fmt.Errorf("assign page id: %w", err)
				}
				wrapper := &pageTree{
					title: sp.name, icon: sp.icon, newID: wrapperID,
					created: time.Now(), updated: time.Now(), children: sp.pages,
				}
				placements = append(placements, &importPlacement{
					spaceID: spaceID, parentID: parentID, pages: []*pageTree{wrapper},
				})
			}
		}
	default:
		// No target: spaces are recreated from the archive. Upload already
		// refused a non-admin (API§2.10); the job checks again.
		if !actor.IsAdmin() {
			return nil, ErrImportForbidden
		}
		names := make([]string, len(spaces))
		for i, sp := range spaces {
			names[i] = sp.name
		}
		unique, err := s.uniqueSpaceNames(ctx, names) // R7-F22: against every live name
		if err != nil {
			return nil, err
		}
		for i, sp := range spaces {
			report.Spaces = append(report.Spaces, unique[i])
			if !strings.HasPrefix(unique[i], sp.name) { // R7-F32: cut to make room for the suffix
				report.Issues = append(report.Issues, ImportIssue{File: sp.file, Reason: "space name cut"})
			}
			// The space itself is created inside writeImport's transaction:
			// a failed page insert must not leave an empty space behind.
			placements = append(placements, &importPlacement{
				pages: sp.pages, newSpace: &space.CreateInput{
					Name:        unique[i],
					Description: sp.description,
					Icon:        sp.icon,
					Visibility:  ref.SpaceVisibilityPrivate,
				},
			})
		}
	}
	return placements, nil
}

// importPlacement is one top-level landing spot: its pages go under
// parentID (nil = the space root) of spaceID, in archive order.
type importPlacement struct {
	spaceID  uuid.UUID // filled in for recreated spaces once they exist inside the write
	parentID *uuid.UUID
	pages    []*pageTree
	// newSpace is set only for a target-less import: the space is recreated
	// inside writeImport's transaction, not before it (MD§7.1, R7-F11).
	newSpace *space.CreateInput
}

// importTask is one page insert; the reconcile entries re-derive the links
// and tags of an inserted page afterwards.
type importTask struct {
	in      page.CreateImportedInput
	spaceID uuid.UUID
}

type reconcileTask struct {
	pageID  uuid.UUID
	spaceID uuid.UUID
	body    string
	fmRaw   string
}

// collectionRestore is one collection page to restore inside the write: its
// imported id, schema and views.
type collectionRestore struct {
	pageID uuid.UUID
	schema json.RawMessage
	views  []collection.ImportedView
}

// writeImport writes the placements in one transaction: every page insert
// (parents before children, siblings in thicket.order order), the collection
// restores, the attachment uploads, then the reconciliation of the whole
// archive. The spaces of a target-less import are recreated at the start of
// that same transaction (MD§7.1, R7-F11), so a failed write leaves nothing
// behind. It returns the number of inserted pages.
func (s *Service) writeImport(ctx context.Context, actor auth.User, placements []*importPlacement, attachments []*attachmentTask) (int, error) {
	pages := 0
	err := database.InTx(ctx, s.pool, func(tx pgx.Tx, _ *db.Queries) error {
		for _, pl := range placements {
			if pl.newSpace == nil {
				continue
			}
			sp, err := s.spaces.CreateInTx(ctx, tx, actor, *pl.newSpace)
			if err != nil {
				return fmt.Errorf("recreate space %q: %w", pl.newSpace.Name, err)
			}
			pl.spaceID = sp.ID
		}

		var tasks []importTask
		var reconciles []reconcileTask
		var restores []collectionRestore
		var walk func(pages []*pageTree, spaceID uuid.UUID, parentID *uuid.UUID)
		walk = func(pages []*pageTree, spaceID uuid.UUID, parentID *uuid.UUID) {
			for _, pg := range sortedPages(pages) {
				tasks = append(tasks, importTask{
					in: page.CreateImportedInput{
						ID:             pg.newID,
						SpaceID:        spaceID,
						ParentID:       parentID,
						Title:          pg.title,
						Icon:           pg.icon,
						FrontmatterRaw: pg.fmRaw,
						ContentMD:      pg.body,
						CreatedAt:      pg.created,
						UpdatedAt:      pg.updated,
					},
					spaceID: spaceID,
				})
				reconciles = append(reconciles, reconcileTask{
					pageID: pg.newID, spaceID: spaceID, body: pg.body, fmRaw: pg.fmRaw,
				})
				if pg.collectionSchema != nil {
					views := make([]collection.ImportedView, 0, len(pg.collectionViews))
					for _, v := range pg.collectionViews {
						views = append(views, v.view)
					}
					restores = append(restores, collectionRestore{
						pageID: pg.newID, schema: pg.collectionSchema, views: views,
					})
				}
				walk(pg.children, spaceID, &pg.newID)
			}
		}
		for _, pl := range placements {
			walk(pl.pages, pl.spaceID, pl.parentID)
		}

		for _, t := range tasks {
			if _, err := s.pages.CreateImportedInTx(ctx, tx, actor, t.in); err != nil {
				return fmt.Errorf("import %q: %w", t.in.Title, err)
			}
			pages++
		}
		for _, r := range restores {
			if err := s.collections.RestoreImportedInTx(ctx, tx, actor, r.pageID, r.schema, r.views); err != nil {
				return fmt.Errorf("import collection: %w", err)
			}
		}
		for _, a := range attachments {
			data, err := readEntry(a.entry)
			if err != nil {
				return fmt.Errorf("import attachment %s: %w", a.filename, err)
			}
			if _, err := s.files.UploadImportedInTx(ctx, tx, actor, a.id, a.pageID, a.filename, bytes.NewReader(data)); err != nil {
				return fmt.Errorf("import attachment %s: %w", a.filename, err)
			}
		}
		for _, r := range reconciles {
			if err := s.pages.ReconcileImportedInTx(ctx, tx, actor, r.pageID, r.spaceID, r.body, r.fmRaw); err != nil {
				return fmt.Errorf("import links of %s: %w", r.pageID, err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return pages, nil
}

// importActor loads the importing user: the job runs for the caller who
// uploaded the archive (the payload's userId).
func (s *Service) importActor(ctx context.Context, userID pgtype.UUID) (auth.User, error) {
	row, err := s.q.GetUserByID(ctx, userID)
	if err != nil {
		return auth.User{}, fmt.Errorf("importing user: %w", err)
	}
	return auth.ToUser(row), nil
}

// resolveImportTarget answers the space and parent the pages land in: the
// payload's spaceId, or the space of the parentId when only that is given.
func (s *Service) resolveImportTarget(ctx context.Context, p zipImportPayload) (uuid.UUID, *uuid.UUID, error) {
	spaceID := pgutil.FromUUID(p.SpaceID)
	if spaceID == uuid.Nil && p.ParentID.Valid {
		row, err := s.q.ExportSpaceOfPage(ctx, p.ParentID)
		if err != nil {
			return uuid.Nil, nil, ErrNotFound
		}
		spaceID = pgutil.FromUUID(row)
	}
	var parentID *uuid.UUID
	if pid := pgutil.FromUUID(p.ParentID); pid != uuid.Nil {
		parentID = &pid
	}
	return spaceID, parentID, nil
}

// uniqueSpaceNames appends a " (2)", " (3)", … suffix where the name is
// taken by a live space or an earlier name of this import (MD§7.1). The
// check runs against every live space, not only the imported names (R7-F22).
// The name is cut where the suffix would take it past the limit (R7-F32).
func (s *Service) uniqueSpaceNames(ctx context.Context, names []string) ([]string, error) {
	rows, err := s.q.AllLiveSpaceNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("check space names: %w", err)
	}
	taken := make(map[string]bool, len(rows))
	for _, name := range rows {
		taken[name] = true
	}
	out := make([]string, len(names))
	for i, name := range names {
		candidate := name
		for k := 2; taken[candidate]; k++ {
			suffix := fmt.Sprintf(clashSuffixSpace, k)
			candidate = truncateRunes(name, importMaxSpaceName-len(suffix)) + suffix
		}
		taken[candidate] = true
		out[i] = candidate
	}
	return out, nil
}

// parseThicketZip walks the archive into its space and page trees. Per-file
// problems (an unreadable entry, invalid front-matter) become report issues
// and the file still imports; an archive that cannot be an export at all
// yields no spaces and the caller fails the job.
func parseThicketZip(zr *zip.Reader) ([]*importSpace, ImportReport) {
	var report ImportReport
	root := exportRoot(zr)

	// rel path -> the trees, in archive order.
	bySpace := map[string]*importSpace{}
	var order []string
	spaceOf := func(folder, file string) *importSpace {
		if sp, ok := bySpace[folder]; ok {
			return sp
		}
		sp := &importSpace{name: folder, file: file}
		bySpace[folder] = sp
		order = append(order, folder)
		return sp
	}

	// The pages of each space, keyed by their path inside the space, so a
	// folder's pages nest under the same-named page (MD§6).
	pagesBySpace := map[string]map[string]*pageTree{}

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		full, err := safeEntryName(f.Name)
		if err != nil {
			continue // checkZipSafely already refused; unreachable
		}
		name := full
		if root != "" {
			rel, ok := strings.CutPrefix(name, root+"/")
			if !ok {
				continue
			}
			name = rel
		}
		if name == attachmentsDir || strings.HasPrefix(name, attachmentsDir+"/") {
			continue // attachments land with M6-T04b2
		}
		folder, rel, hasSlash := strings.Cut(name, "/")
		if !hasSlash {
			continue // a stray file outside any space folder
		}
		sp := spaceOf(folder, strings.TrimSuffix(full, "/"+rel))
		switch {
		case rel == spaceMetaName:
			data, err := readEntry(f)
			if err != nil {
				report.Issues = append(report.Issues, ImportIssue{File: full, Reason: "unreadable"})
				continue
			}
			sp.file = full
			applySpaceMeta(sp, folder, data)
		case strings.HasSuffix(rel, pageFileExt):
			if f.UncompressedSize64 > maxPageFileBytes {
				report.Issues = append(report.Issues, ImportIssue{File: full, Reason: "oversized, skipped"})
				continue
			}
			data, err := readEntry(f)
			if err != nil {
				report.Issues = append(report.Issues, ImportIssue{File: full, Reason: "unreadable"})
				continue
			}
			pg, issue := parseThicketPageFile(full, data)
			if issue != nil {
				report.Issues = append(report.Issues, *issue)
			}
			pages := pagesBySpace[folder]
			if pages == nil {
				pages = map[string]*pageTree{}
				pagesBySpace[folder] = pages
			}
			pages[rel] = pg
		}
	}

	// Nest each space's pages by their folder path and attach them to the
	// space: the parent of "A/B.md" is the page "A.md", else "A" is a
	// grouping folder and the page nests one level up (MD§6).
	for _, folder := range order {
		sp := bySpace[folder]
		pages := pagesBySpace[folder]
		if len(pages) == 0 {
			continue // an empty space folder imports nothing
		}
		byKey := make(map[string]*pageTree, len(pages))
		for rel, pg := range pages {
			byKey[strings.TrimSuffix(rel, pageFileExt)] = pg
		}
		var roots []*pageTree
		for rel, pg := range pages {
			var parent *pageTree
			for parentRel := path.Dir(strings.TrimSuffix(rel, pageFileExt)); parentRel != "." && parentRel != ""; parentRel = path.Dir(parentRel) {
				if found, ok := byKey[parentRel]; ok {
					parent = found
					break
				}
			}
			if parent != nil {
				parent.children = append(parent.children, pg)
			} else {
				roots = append(roots, pg)
			}
		}
		sp.pages = sortedPages(roots) // the pages map is unordered; keep the tree deterministic
		var fix func(pg *pageTree)
		fix = func(pg *pageTree) {
			pg.children = sortedPages(pg.children)
			for _, child := range pg.children {
				fix(child)
			}
		}
		for _, pg := range sp.pages {
			fix(pg)
		}
	}

	spaces := make([]*importSpace, 0, len(order))
	for _, folder := range order {
		sp := bySpace[folder]
		if sp.hasMeta || len(sp.pages) > 0 { // R7-F14: empty spaces survive too
			if cleanSpaceFields(sp) {
				report.Issues = append(report.Issues, ImportIssue{File: sp.file, Reason: "space name, description or icon cleaned"})
			}
			spaces = append(spaces, sp)
		}
	}
	return spaces, report
}

// commonRoot answers the archive's single top-level directory, or "" when
// the entries sit at several roots.
func commonRoot(zr *zip.Reader) string {
	root := ""
	first := true
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name, err := safeEntryName(f.Name)
		if err != nil {
			return ""
		}
		seg, _, _ := strings.Cut(name, "/")
		if first {
			root, first = seg, false
			continue
		}
		if seg != root {
			return ""
		}
	}
	return root
}

// exportRoot answers the directory every entry sits under, or "" when the
// entries sit at several roots or the root is not a space folder: the single
// top directory is itself the space folder then (MD§6 names the space in its
// _space.yaml) and its contents are the space's.
func exportRoot(zr *zip.Reader) string {
	root := commonRoot(zr)
	if root != "" && archiveHasFile(zr, root+"/"+spaceMetaName) {
		root = ""
	}
	return root
}

// maxPageFileBytes caps one .md entry of an import (R7-F28): page files are
// read whole and held until the write. readEntry stops at the declared size,
// so checking that before reading is enough.
const maxPageFileBytes = 10 << 20 // 10 MiB

func readEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return ReadEntrySafe(rc, f.UncompressedSize64)
}

// archiveHasFile answers whether the archive holds the given clean path.
func archiveHasFile(zr *zip.Reader, name string) bool {
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean, err := safeEntryName(f.Name)
		if err == nil && clean == name {
			return true
		}
	}
	return false
}

// applySpaceMeta reads a space folder's _space.yaml (MD§6). A broken file
// leaves the folder name as the space name. The flag marks the folder as a
// real space, also when it holds no pages (R7-F14).
func applySpaceMeta(sp *importSpace, folder string, data []byte) {
	sp.hasMeta = true
	var doc struct {
		Name        string  `yaml:"name"`
		Description *string `yaml:"description"`
		Icon        *string `yaml:"icon"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil || strings.TrimSpace(doc.Name) == "" {
		sp.name = folder
		return
	}
	sp.name = doc.Name
	if doc.Description != nil {
		sp.description = *doc.Description
	}
	if doc.Icon != nil {
		sp.icon = *doc.Icon
	}
}

// parseThicketPageFile parses one page file (MD§6): the user's front-matter
// text stays byte-identical above the thicket: block, which carries the id,
// the timestamps, the sibling order and the real title. A file whose
// front-matter cannot be read is imported with the block kept as text in
// its body and is listed as an issue (MD§7.1).
func parseThicketPageFile(name string, data []byte) (*pageTree, *ImportIssue) {
	pg := &pageTree{file: name, title: pageBaseName(name)}
	newID, idErr := uuid.NewV7()
	raw := string(data)
	text := cleanText(raw) // R7-F06: NUL / invalid UTF-8 never reach Postgres
	dirty := text != raw
	fm, body := frontmatter.Split(text)

	block, userFM, ok := splitThicketBlock(fm)
	var doc struct {
		Thicket thicketMeta `yaml:"thicket"`
	}
	if ok {
		ok = yaml.Unmarshal([]byte(block), &doc) == nil
	}
	meta := doc.Thicket
	if !ok || idErr != nil {
		return invalidPageFile(name, text, pg, newID)
	}

	oldID, err := uuid.Parse(strings.TrimSpace(meta.ID))
	if err != nil || meta.CreatedAt == "" || meta.UpdatedAt == "" {
		return invalidPageFile(name, text, pg, newID)
	}
	created, err := time.Parse(time.RFC3339, meta.CreatedAt)
	if err != nil {
		return invalidPageFile(name, text, pg, newID)
	}
	updated, err := time.Parse(time.RFC3339, meta.UpdatedAt)
	if err != nil {
		return invalidPageFile(name, text, pg, newID)
	}

	if meta.Title != nil {
		pg.title = *meta.Title
	}
	pg.icon = meta.Icon
	// R7-F06: the user's front-matter must survive parsing and JSON, exactly
	// as marshalProperties in page/service.go does inside the write; a file
	// that fails is kept as text (MD§7.1).
	if !validUserFrontmatter(userFM) {
		return invalidPageFile(name, text, pg, newID)
	}
	// Before the fields below are set: a file kept as text carries none of them.
	if meta.Collection.Kind != 0 {
		schema, views, err := collection.ParseCollection(&meta.Collection)
		if err != nil || !validCollection(schema, views) {
			return invalidPageFile(name, text, pg, newID)
		}
		pg.collectionSchema = schema
		for _, v := range views {
			pg.collectionViews = append(pg.collectionViews, importedView{
				oldID: v.ID,
				view:  collection.ImportedView{Name: v.Name, Type: v.Type, Definition: v.Definition},
			})
		}
	}
	pg.fmRaw = userFM
	pg.body = body
	pg.order = meta.Order
	pg.oldID = oldID.String()
	pg.newID = newID
	pg.created, pg.updated = created, updated
	// R7-F06: always clean the fields; raw dirt does not rule out a long title.
	if cleaned := cleanPageFields(pg); cleaned || dirty {
		return pg, &ImportIssue{File: name, Reason: "title, icon or content cleaned"}
	}
	return pg, nil
}

// invalidPageFile is the MD§7.1 partial-failure path: the page imports with
// the whole file kept as text in its body and is listed in the report. It
// carries a new id like every page, so links and the insert work unchanged;
// its title is still cleaned (R7-F06), so an oversized or NUL-carrying name
// cannot abort the write.
func invalidPageFile(name, text string, pg *pageTree, newID uuid.UUID) (*pageTree, *ImportIssue) {
	pg.body = text
	_ = cleanPageFields(pg)
	pg.newID = newID
	pg.created, pg.updated = time.Now(), time.Now()
	return pg, &ImportIssue{File: name, Reason: "invalid front-matter, kept as text"}
}

// importMaxTitle mirrors page.maxTitle, importMaxIcon the icon limit of pages
// and spaces, the other two the limits of space.CreateInput: the validators
// count runes.
const (
	importMaxTitle            = 500
	importMaxIcon             = 32
	importMaxSpaceName        = 100
	importMaxSpaceDescription = 1000
)

// cleanText removes NUL bytes and invalid UTF-8 (R7-F06): Postgres refuses
// them in text columns, and one such byte must not abort the whole import.
func cleanText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", "")
}

// cleanIssueFiles removes NUL bytes and invalid UTF-8 from the file names a
// report lists (R7-F36): the report is stored in jobs.result, and jsonb
// refuses a NUL, which would strand the job on RUNNING forever.
func cleanIssueFiles(report *ImportReport) {
	for i := range report.Issues {
		report.Issues[i].File = cleanText(report.Issues[i].File)
	}
}

// truncateRunes cuts s to at most n runes.
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// cleanIcon drops an icon that is too long or holds a NUL (R7-F33): cutting it
// could leave half an emoji, so nothing of it is kept.
func cleanIcon(icon string) string {
	if strings.ContainsRune(icon, 0) || utf8.RuneCountInString(icon) > importMaxIcon {
		return ""
	}
	return cleanText(icon)
}

// cleanPageFields sanitizes one imported page (R7-F06): the title is cut to
// importMaxTitle runes, a bad icon is dropped and NUL bytes / invalid UTF-8 are
// removed from the title, front-matter and body. It answers whether anything
// changed.
func cleanPageFields(pg *pageTree) bool {
	changed := false
	if t := truncateRunes(cleanText(pg.title), importMaxTitle); t != pg.title {
		pg.title = t
		changed = true
	}
	if i := cleanIcon(pg.icon); i != pg.icon {
		pg.icon = i
		changed = true
	}
	if f := cleanText(pg.fmRaw); f != pg.fmRaw {
		pg.fmRaw = f
		changed = true
	}
	if b := cleanText(pg.body); b != pg.body {
		pg.body = b
		changed = true
	}
	return changed
}

// cleanSpaceFields does the same for a space's name, description and icon
// (R7-F32, R7-F33).
func cleanSpaceFields(sp *importSpace) bool {
	name := truncateRunes(cleanText(sp.name), importMaxSpaceName)
	if strings.TrimSpace(name) == "" {
		name = "Untitled" // nothing but NUL bytes
	}
	description := truncateRunes(cleanText(sp.description), importMaxSpaceDescription)
	icon := cleanIcon(sp.icon)
	changed := name != sp.name || description != sp.description || icon != sp.icon
	sp.name, sp.description, sp.icon = name, description, icon
	return changed
}

// validUserFrontmatter reports whether the user's front-matter survives both
// parsing and JSON marshalling — exactly what marshalProperties in
// page/service.go does inside the write transaction (R7-F06) — and holds no
// NUL, which jsonb refuses. Empty text is valid: it yields an empty properties
// object.
func validUserFrontmatter(fm string) bool {
	if fm == "" {
		return true
	}
	props, err := frontmatter.Parse(fm)
	if err != nil || holdsNUL(props) {
		return false
	}
	_, err = json.Marshal(props)
	return err == nil
}

// validCollection reports whether an exported collection definition can be
// stored: it holds valid JSON without a NUL, which jsonb and text columns
// refuse (R7-F06), and passes the API's own rules (R7-F34).
func validCollection(schema json.RawMessage, views []collection.ExportedView) bool {
	storable := func(raw json.RawMessage) bool {
		var v any
		return json.Unmarshal(raw, &v) == nil && !holdsNUL(v)
	}
	return storable(schema) && !slices.ContainsFunc(views, func(v collection.ExportedView) bool {
		return holdsNUL(v.Name) || holdsNUL(v.Type) || !storable(v.Definition)
	}) && collection.ValidateImported(schema, views) == nil
}

// holdsNUL reports whether a parsed front-matter value has a NUL in any key or
// string. cleanText cannot see it: YAML writes it as an escape ("a\0b").
func holdsNUL(v any) bool {
	switch v := v.(type) {
	case string:
		return strings.ContainsRune(v, 0)
	case []any:
		return slices.ContainsFunc(v, holdsNUL)
	case map[string]any:
		for key, item := range v {
			if holdsNUL(key) || holdsNUL(item) {
				return true
			}
		}
	}
	return false
}

// pageBaseName is a page file's base name without the extension.
func pageBaseName(name string) string {
	return strings.TrimSuffix(path.Base(name), pageFileExt)
}

// splitThicketBlock cuts the trailing thicket: block off the front-matter:
// the block is appended after the user's text (MD§6), so the last top-level
// "thicket:" line starts it. The user's text cannot hold that line itself:
// the reserved key is never stored in front-matter (MD§2.1).
func splitThicketBlock(fm string) (block, userFM string, ok bool) {
	if fm == "" {
		return "", "", false
	}
	start, found := -1, false
	offset := 0
	for _, line := range strings.SplitAfter(fm, "\n") {
		if line == thicketFrontKey || line == thicketFrontKey+"\n" {
			start, found = offset, true
		}
		offset += len(line)
	}
	if !found {
		return "", "", false
	}
	return fm[start:], fm[:start], true
}

// importLinkRe matches wiki page links and embeds; the bang is the embed
// prefix.
var importLinkRe = regexp.MustCompile(`(!?)\[\[([^[\]]+)\]\]`)

// rewriteImportLinks maps the archive's page ids onto the imported ones
// (MD§7): [[Title|<old>]] and ![[Title|<old>]] become [[Title|<new>]].
// Ids the archive does not carry — links outside the export, Obsidian
// aliases — stay as they are. The counts tally both outcomes (API§2.10,
// R7-F15): rewritten links are resolved, every other page link unresolved.
func rewriteImportLinks(body string, ids map[string]uuid.UUID) (string, linkCounts) {
	var counts linkCounts
	if len(ids) == 0 {
		return body, counts
	}
	out := importLinkRe.ReplaceAllStringFunc(body, func(match string) string {
		sub := importLinkRe.FindStringSubmatch(match)
		display, alias, ok := strings.Cut(sub[2], "|")
		if !ok {
			counts.unresolved++ // an unresolved [[Title]] has nothing to point at
			return match
		}
		newID, ok := ids[strings.TrimSpace(alias)]
		if !ok {
			counts.unresolved++ // a link to outside the export stays untouched
			return match
		}
		counts.resolved++
		return sub[1] + "[[" + display + "|" + newID.String() + "]]"
	})
	return out, counts
}

// relPageLinkRe matches a standard Markdown link [text](target): the bang is
// an image prefix, text holds no brackets and target has no whitespace or
// parentheses (the export's EncodeRelPath percent-escapes those).
var relPageLinkRe = regexp.MustCompile(`(!?)\[([^\[\]]+)\]\(([^()\s]+\.md)\)`)

// rewriteRelativePageLinks restores the RELATIVE export option (MD§6, R7-F08):
// a link like [Title](../Other/Title.md) whose URL-decoded target, resolved
// against the page's folder, names a page of the archive becomes [[Title|new id]].
// Every other link — external URLs, non-.md targets and unknown paths — stays.
// The counts tally the .md page links: rewritten ones resolved, every other
// (images and external URLs excepted) unresolved (API§2.10, R7-F15, R7-F31).
func rewriteRelativePageLinks(pg *pageTree, byFile map[string]*pageTree) (string, linkCounts) {
	dir := path.Dir(pg.file) // the folder of pg.file inside the archive
	var counts linkCounts
	out := relPageLinkRe.ReplaceAllStringFunc(pg.body, func(match string) string {
		sub := relPageLinkRe.FindStringSubmatch(match)
		if sub[1] == "!" { // images are not page links; embeds stay wiki syntax
			return match
		}
		if externalURLRe.MatchString(sub[3]) { // R7-F31: a URL, not a page of an archive
			return match
		}
		target, ok := decodeRelPath(sub[3])
		if !ok || target == "" {
			counts.unresolved++ // a page path the archive cannot name
			return match
		}
		page, ok := byFile[path.Join(dir, target)] // Join also cleans ../ and absolute paths
		if !ok {
			counts.unresolved++ // an unknown page path stays as it is
			return match
		}
		counts.resolved++
		return "[[" + sub[2] + "|" + page.newID.String() + "]]"
	})
	return out, counts
}

// decodeRelPath reverses EncodeRelPath: each "/" segment is URL-unescaped.
func decodeRelPath(s string) (string, bool) {
	parts := strings.Split(s, "/")
	for i, p := range parts {
		u, err := url.PathUnescape(p)
		if err != nil {
			return "", false
		}
		parts[i] = u
	}
	return strings.Join(parts, "/"), true
}

// uuidSegRe is a UUID in the canonical form the rewrites match.
const uuidSegRe = `[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}`

// importAttachmentSegRe matches an attachment entry or link segment:
// <fileId>-<filename>, the export's _attachments naming (MD§6).
var importAttachmentSegRe = regexp.MustCompile(`(` + uuidSegRe + `)-([^)\s]+)`)

// importAttachmentRe matches a page link into the export's _attachments
// directory: ](<relative path>)_attachments/<fileId>-<filename>.
var importAttachmentRe = regexp.MustCompile(`\]\((?:[^()\s]*/)?` + attachmentsDir + `/` + importAttachmentSegRe.String() + `\)`)

// importAttachment is one _attachments/ member of the archive.
type importAttachment struct {
	entry    *zip.File
	oldID    string
	filename string
}

// attachmentTask is one attachment upload inside the import transaction: the
// pre-assigned id, the imported page it belongs to and the entry to store.
type attachmentTask struct {
	id       uuid.UUID
	pageID   uuid.UUID
	filename string
	entry    *zip.File
}

// thicketZipAttachments walks the archive's _attachments directory. Entries
// that are not <fileId>-<filename> are not export attachments; entries no
// page references are ignored by the planner.
func thicketZipAttachments(zr *zip.Reader) []*importAttachment {
	prefix := attachmentsDir + "/"
	if root := exportRoot(zr); root != "" {
		prefix = root + "/" + prefix
	}
	var out []*importAttachment
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name, err := safeEntryName(f.Name)
		if err != nil {
			continue // checkZipSafely already refused; unreachable
		}
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok {
			continue
		}
		oldID, filename, ok := splitAttachmentSeg(rest)
		if !ok {
			continue
		}
		out = append(out, &importAttachment{entry: f, oldID: oldID, filename: filename})
	}
	return out
}

// splitAttachmentSeg splits a "<fileId>-<filename>" segment. The match must
// cover the whole segment: a bare Find with "$" would let the greedy
// filename capture the anchor as a literal character.
func splitAttachmentSeg(seg string) (oldID, filename string, ok bool) {
	loc := importAttachmentSegRe.FindStringIndex(seg)
	if loc == nil || loc[0] != 0 || loc[1] != len(seg) {
		return "", "", false
	}
	sub := importAttachmentSegRe.FindStringSubmatch(seg)
	return sub[1], sub[2], true
}

// planImportAttachments prepares the archive's attachments for the write
// (MD§6, MD§7.1): oversized and denied-type entries are skipped and listed,
// every referencing page gets its own new file id — one row per page, like
// the source instance — and the relative links are rewritten back to
// instance URLs before the insert. Links to entries the archive does not
// carry, or that were skipped, stay as they are.
func (s *Service) planImportAttachments(zr *zip.Reader, spaces []*importSpace) ([]*attachmentTask, []ImportIssue) {
	byKey := map[string]*importAttachment{}
	var issues []ImportIssue
	for _, att := range thicketZipAttachments(zr) {
		key := att.oldID + "-" + att.filename
		if _, seen := byKey[key]; seen {
			continue
		}
		if att.entry.UncompressedSize64 > uint64(s.files.MaxSize()) {
			issues = append(issues, ImportIssue{File: key, Reason: "oversized, skipped"})
			continue
		}
		head, err := peekEntry(att.entry, 512)
		if err != nil {
			issues = append(issues, ImportIssue{File: key, Reason: "unreadable, skipped"})
			continue
		}
		if file.DeniedMIME(file.SniffMIME(att.filename, head)) {
			issues = append(issues, ImportIssue{File: key, Reason: "denied file type, skipped"})
			continue
		}
		byKey[key] = att
	}

	var tasks []*attachmentTask
	for _, sp := range spaces {
		forEachPageTree(sp.pages, func(pg *pageTree) { // R7-F25: the shared walk
			per := map[string]uuid.UUID{}
			pg.body = importAttachmentRe.ReplaceAllStringFunc(pg.body, func(match string) string {
				sub := importAttachmentRe.FindStringSubmatch(match)
				att := lookupImportAttachment(byKey, sub[1], sub[2])
				if att == nil {
					return match // not in the archive, or skipped: leave the link
				}
				key := att.oldID + "-" + att.filename
				newID, ok := per[key]
				if !ok {
					id, err := uuid.NewV7()
					if err != nil {
						return match
					}
					per[key] = id
					newID = id
					tasks = append(tasks, &attachmentTask{
						id: id, pageID: pg.newID, filename: att.filename, entry: att.entry,
					})
				}
				return "](/api/v1/files/" + newID.String() + "/" + att.filename + ")"
			})
		})
	}
	return tasks, issues
}

// lookupImportAttachment finds the accepted entry by the id and the filename
// as the link carries it — percent-encoded by the export's path encoder — or
// as the entry names it.
func lookupImportAttachment(byKey map[string]*importAttachment, oldID, filename string) *importAttachment {
	if att, ok := byKey[oldID+"-"+filename]; ok {
		return att
	}
	if decoded, err := url.PathUnescape(filename); err == nil {
		return byKey[oldID+"-"+decoded]
	}
	return nil
}

func peekEntry(f *zip.File, n int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(io.LimitReader(rc, n))
}

// thicketViewBlockRe matches a ```thicket-view fence (MD§3.5); the body
// lines map the collection page and the view by their archive ids.
var (
	thicketViewBlockRe = regexp.MustCompile("(?s)```thicket-view\n(.*?)```")
	thicketViewCollRe  = regexp.MustCompile(`(?m)^(collection: )(` + uuidSegRe + `)$`)
	thicketViewIDRe    = regexp.MustCompile(`(?m)^(view: )(` + uuidSegRe + `)$`)
)

// rewriteImportViewBlocks maps the thicket-view blocks onto the imported
// ids (MD§7): the collection page id comes from the page map, the view id
// from the collection's views. Ids the archive does not carry stay as they
// are.
func rewriteImportViewBlocks(body string, pageIDs, viewIDs map[string]uuid.UUID) string {
	if len(pageIDs) == 0 && len(viewIDs) == 0 {
		return body
	}
	return thicketViewBlockRe.ReplaceAllStringFunc(body, func(block string) string {
		block = thicketViewCollRe.ReplaceAllStringFunc(block, func(match string) string {
			sub := thicketViewCollRe.FindStringSubmatch(match)
			if id, ok := pageIDs[sub[2]]; ok {
				return sub[1] + id.String()
			}
			return match
		})
		return thicketViewIDRe.ReplaceAllStringFunc(block, func(match string) string {
			sub := thicketViewIDRe.FindStringSubmatch(match)
			if id, ok := viewIDs[sub[2]]; ok {
				return sub[1] + id.String()
			}
			return match
		})
	})
}

// sortedPages orders siblings by their thicket.order, then their title.
func sortedPages(pages []*pageTree) []*pageTree {
	out := slices.Clone(pages)
	slices.SortStableFunc(out, func(a, b *pageTree) int {
		if c := cmp.Compare(a.order, b.order); c != 0 {
			return c
		}
		if c := strings.Compare(a.title, b.title); c != 0 {
			return c
		}
		return strings.Compare(a.file, b.file)
	})
	return out
}
