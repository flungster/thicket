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
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.yaml.in/yaml/v4"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/db"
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
	Pages  int           `json:"pages"`
	Spaces []string      `json:"spaces,omitempty"` // the recreated space names
	Issues []ImportIssue `json:"issues,omitempty"` // bad files, listed not fatal
}

// ImportIssue is one bad file of an import that still ran (MD§7.1).
type ImportIssue struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

// importSpace is one space folder of the archive.
type importSpace struct {
	name        string // from _space.yaml, else the folder name
	description string
	icon        string
	pages       []*pageTree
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
}

// thicketMeta is the thicket: block of a page file (MD§6). The collection
// key lands with M6-T04b2 and is ignored here.
type thicketMeta struct {
	ID        string  `yaml:"id"`
	Icon      string  `yaml:"icon"`
	CreatedAt string  `yaml:"createdAt"`
	UpdatedAt string  `yaml:"updatedAt"`
	Order     int     `yaml:"order"`
	Title     *string `yaml:"title"`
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
	// over the whole archive first, then rewrite the links and embeds (MD§7).
	ids := map[string]uuid.UUID{}
	var forEachPage func(pages []*pageTree, fn func(*pageTree))
	forEachPage = func(pages []*pageTree, fn func(*pageTree)) {
		for _, pg := range pages {
			fn(pg)
			forEachPage(pg.children, fn)
		}
	}
	for _, sp := range spaces {
		forEachPage(sp.pages, func(pg *pageTree) {
			if pg.oldID != "" {
				ids[pg.oldID] = pg.newID
			}
		})
	}
	for _, sp := range spaces {
		forEachPage(sp.pages, func(pg *pageTree) {
			if pg.oldID != "" {
				pg.body = rewriteImportLinks(pg.body, ids)
			}
		})
	}

	var placements []*importPlacement
	switch {
	case p.SpaceID.Valid || p.ParentID.Valid:
		spaceID, parentID, err := s.resolveImportTarget(ctx, p)
		if err != nil {
			return ImportReport{}, err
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
					return ImportReport{}, fmt.Errorf("assign page id: %w", err)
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
			return ImportReport{}, ErrImportForbidden
		}
		names := make([]string, len(spaces))
		for i, sp := range spaces {
			names[i] = sp.name
		}
		unique, err := s.uniqueSpaceNames(ctx, names)
		if err != nil {
			return ImportReport{}, err
		}
		for i, sp := range spaces {
			created, err := s.spaces.Create(ctx, actor, space.CreateInput{
				Name:        unique[i],
				Description: sp.description,
				Icon:        sp.icon,
				Visibility:  ref.SpaceVisibilityPrivate,
			})
			if err != nil {
				return ImportReport{}, fmt.Errorf("recreate space %q: %w", unique[i], err)
			}
			report.Spaces = append(report.Spaces, unique[i])
			placements = append(placements, &importPlacement{
				spaceID: created.ID, pages: sp.pages,
			})
		}
	}

	if err := s.writeImport(ctx, actor, placements); err != nil {
		return ImportReport{}, err
	}
	return report, nil
}

// importPlacement is one top-level landing spot: its pages go under
// parentID (nil = the space root) of spaceID, in archive order.
type importPlacement struct {
	spaceID  uuid.UUID
	parentID *uuid.UUID
	pages    []*pageTree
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

// writeImport writes the placements in one transaction: every page insert
// (parents before children, siblings in thicket.order order), then the
// reconciliation of the whole archive.
func (s *Service) writeImport(ctx context.Context, actor auth.User, placements []*importPlacement) error {
	var tasks []importTask
	var reconciles []reconcileTask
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
			walk(pg.children, spaceID, &pg.newID)
		}
	}
	for _, pl := range placements {
		walk(pl.pages, pl.spaceID, pl.parentID)
	}

	return database.InTx(ctx, s.pool, func(tx pgx.Tx, _ *db.Queries) error {
		for _, t := range tasks {
			if _, err := s.pages.CreateImportedInTx(ctx, tx, actor, t.in); err != nil {
				return fmt.Errorf("import %q: %w", t.in.Title, err)
			}
		}
		for _, r := range reconciles {
			if err := s.pages.ReconcileImportedInTx(ctx, tx, actor, r.pageID, r.spaceID, r.body, r.fmRaw); err != nil {
				return fmt.Errorf("import links of %s: %w", r.pageID, err)
			}
		}
		return nil
	})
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
// taken by a live space or an earlier name of this import (MD§7.1).
func (s *Service) uniqueSpaceNames(ctx context.Context, names []string) ([]string, error) {
	rows, err := s.q.LiveSpaceNames(ctx, names)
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
			candidate = name + fmt.Sprintf(clashSuffixSpace, k)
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
	root := commonRoot(zr)
	if root != "" && archiveHasFile(zr, root+"/"+spaceMetaName) {
		// The single top directory is itself the space folder (MD§6 names
		// the space in its _space.yaml); its contents are the space's.
		root = ""
	}

	// rel path -> the trees, in archive order.
	bySpace := map[string]*importSpace{}
	var order []string
	spaceOf := func(folder string) *importSpace {
		if sp, ok := bySpace[folder]; ok {
			return sp
		}
		sp := &importSpace{name: folder}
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
		sp := spaceOf(folder)
		switch {
		case rel == spaceMetaName:
			data, err := readEntry(f)
			if err != nil {
				report.Issues = append(report.Issues, ImportIssue{File: full, Reason: "unreadable"})
				continue
			}
			applySpaceMeta(sp, folder, data)
		case strings.HasSuffix(rel, pageFileExt):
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
		sp.pages = roots
	}

	spaces := make([]*importSpace, 0, len(order))
	for _, folder := range order {
		if sp := bySpace[folder]; len(sp.pages) > 0 {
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
// leaves the folder name as the space name.
func applySpaceMeta(sp *importSpace, folder string, data []byte) {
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
	text := string(data)
	fm, body := frontmatter.Split(text)

	block, userFM, ok := splitThicketBlock(fm)
	var doc struct {
		Thicket thicketMeta `yaml:"thicket"`
	}
	if ok {
		ok = yaml.Unmarshal([]byte(block), &doc) == nil
	}
	meta := doc.Thicket
	if !ok {
		return invalidPageFile(name, text, pg)
	}

	oldID, err := uuid.Parse(strings.TrimSpace(meta.ID))
	if err != nil || meta.CreatedAt == "" || meta.UpdatedAt == "" {
		return invalidPageFile(name, text, pg)
	}
	created, err := time.Parse(time.RFC3339, meta.CreatedAt)
	if err != nil {
		return invalidPageFile(name, text, pg)
	}
	updated, err := time.Parse(time.RFC3339, meta.UpdatedAt)
	if err != nil {
		return invalidPageFile(name, text, pg)
	}
	newID, err := uuid.NewV7()
	if err != nil {
		return invalidPageFile(name, text, pg)
	}

	if meta.Title != nil {
		pg.title = *meta.Title
	}
	pg.icon = meta.Icon
	pg.fmRaw = userFM
	pg.body = body
	pg.order = meta.Order
	pg.oldID = oldID.String()
	pg.newID = newID
	pg.created, pg.updated = created, updated
	return pg, nil
}

// invalidPageFile is the MD§7.1 partial-failure path: the page imports with
// the whole file kept as text in its body and is listed in the report.
func invalidPageFile(name, text string, pg *pageTree) (*pageTree, *ImportIssue) {
	pg.body = text
	pg.created, pg.updated = time.Now(), time.Now()
	return pg, &ImportIssue{File: name, Reason: "invalid front-matter, kept as text"}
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
// aliases — stay as they are.
func rewriteImportLinks(body string, ids map[string]uuid.UUID) string {
	if len(ids) == 0 {
		return body
	}
	return importLinkRe.ReplaceAllStringFunc(body, func(match string) string {
		sub := importLinkRe.FindStringSubmatch(match)
		display, alias, ok := strings.Cut(sub[2], "|")
		if !ok {
			return match // an unresolved [[Title]] has nothing to point at
		}
		newID, ok := ids[strings.TrimSpace(alias)]
		if !ok {
			return match
		}
		return sub[1] + "[[" + display + "|" + newID.String() + "]]"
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
