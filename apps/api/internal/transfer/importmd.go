// importmd.go — the Markdown folder and Obsidian vault importer (MD§7): a
// ZIP of .md files becomes one wrapper page ("Imported Markdown <date>" or
// "Imported from Obsidian <date>") under the chosen target, so trashing it
// undoes the import. Folders become pages (a folder with a same-named .md
// sibling merges into that page), [[target|alias]] links resolve by file
// name, ![[image.png]] embeds become attachments, front-matter is kept
// as-is, and .obsidian/ stays out. The pages reuse the Thicket importer's
// write path: new ids up front, one transaction, then the reconciliation of
// the whole import.

package transfer

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/frontmatter"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// mdEmbedRe matches an Obsidian embed: ![[target]] or ![[target|sizing]].
var mdEmbedRe = regexp.MustCompile(`!\[\[([^[\]]+)\]\]`)

// mdNode is one folder of the vault, with the same-named .md sibling merged
// into it (MD§7). A folder without one becomes an empty page titled after
// the folder.
type mdNode struct {
	name     string
	md       *zip.File // the same-named .md, if any
	children []*mdNode // subfolders, in first-seen order
}

// mdParse is the walked archive: the page tree and the non-Markdown entries.
// Full paths and base names live in separate maps (R7-F23), so a file name
// two entries share resolves by the shortest path, not archive order.
type mdParse struct {
	trees       []*pageTree
	filesByPath map[string]*zip.File // lowercased archive path -> entry
	filesByBase map[string]*zip.File // lowercased base name -> the shortest-path entry
	report      ImportReport
}

// parseMdZip walks the archive (MD§7): .md files become pages, every other
// entry seeds the folder tree and the attachment index, dot segments
// (.obsidian/, .git/, ._ files) stay out. An archive without a single .md
// file is not a Markdown import.
func parseMdZip(zr *zip.Reader) (mdParse, error) {
	var out mdParse
	out.filesByPath = map[string]*zip.File{}
	out.filesByBase = map[string]*zip.File{}
	nodes := []*mdNode{}
	mdFiles := 0
	for _, f := range zr.File {
		name, err := safeEntryName(f.Name)
		if err != nil {
			continue // checkZipSafely already refused; unreachable
		}
		if hasHiddenSegment(name) {
			continue
		}
		if f.FileInfo().IsDir() {
			addMdNodes(&nodes, strings.Split(strings.Trim(name, "/"), "/"), nil)
			continue
		}
		if strings.EqualFold(path.Ext(name), pageFileExt) {
			mdFiles++
			if f.UncompressedSize64 > maxPageFileBytes { // R7-F28
				out.report.Issues = append(out.report.Issues, ImportIssue{File: name, Reason: "oversized, skipped"})
				continue
			}
			rel := strings.TrimSuffix(name, path.Ext(name))
			addMdNodes(&nodes, strings.Split(rel, "/"), f)
			continue
		}
		out.filesByPath[strings.ToLower(name)] = f // paths are unique in a ZIP
		base := strings.ToLower(path.Base(name))
		if old, ok := out.filesByBase[base]; !ok || len(name) < len(old.Name) {
			out.filesByBase[base] = f // R7-F23: the shortest path wins, not archive order
		}
	}
	if mdFiles == 0 {
		return mdParse{}, errors.New("the archive has no Markdown files")
	}

	// Folders and pages become the page tree, one id per page, the time of
	// import as its timestamps (MD§7.1).
	now := time.Now()
	out.trees = mdNodesToPages(nodes, now, &out.report)
	forEachPageTree(out.trees, func(pg *pageTree) {
		id, err := uuid.NewV7()
		if err != nil {
			return
		}
		pg.newID = id
	})
	return out, nil
}

// forEachPageTree visits every page of the tree, parents before children. It
// is shared by both importers (R7-F25).
func forEachPageTree(pages []*pageTree, fn func(*pageTree)) {
	for _, pg := range pages {
		fn(pg)
		forEachPageTree(pg.children, fn)
	}
}

func (s *Service) importMarkdownZip(ctx context.Context, zr *zip.Reader, p zipImportPayload) (ImportReport, error) {
	actor, err := s.importActor(ctx, p.UserID)
	if err != nil {
		return ImportReport{}, err
	}
	parsed, err := parseMdZip(zr)
	if err != nil {
		return ImportReport{}, err
	}
	report := parsed.report
	trees := parsed.trees

	// The embeds first: every file the vault carries becomes an attachment
	// with its own id per page and an instance URL, so the link rewrite
	// afterwards only still sees page links.
	attTasks, attIssues := s.planMdEmbeds(trees, parsed.filesByPath, parsed.filesByBase)
	report.Issues = append(report.Issues, attIssues...)

	// Then the [[target|alias]] links, resolved by file name (MD§7).
	pageIDs := map[string]uuid.UUID{}
	for _, pg := range trees {
		collectMdPageIDs(pageIDs, pg, "")
	}
	var counts linkCounts // API§2.10 (R7-F15): resolved and unresolved page links
	forEachPageTree(trees, func(pg *pageTree) {
		var c linkCounts
		pg.body, c = rewriteMdLinks(pg.body, pageIDs)
		counts.add(c)
	})
	report.LinksResolved = counts.resolved
	report.LinksUnresolved = counts.unresolved

	// The wrapper page keeps the whole import under one page, so trashing it
	// undoes the import (MD§7.1).
	now := time.Now()
	wrapperTitle := "Imported Markdown " + now.Format("2006-01-02")
	if p.Source == string(ref.ImportSourceObsidian) { // the generated ref keys (R7-F19)
		wrapperTitle = "Imported from Obsidian " + now.Format("2006-01-02")
	}
	wrapperID, err := uuid.NewV7()
	if err != nil {
		return ImportReport{}, fmt.Errorf("assign wrapper id: %w", err)
	}
	wrapper := &pageTree{
		title: wrapperTitle, newID: wrapperID,
		created: now, updated: now, children: trees,
	}

	spaceID, parentID, err := s.resolveImportTarget(ctx, p)
	if err != nil {
		return ImportReport{}, err
	}
	placements := []*importPlacement{{
		spaceID:  spaceID,
		parentID: parentID,
		pages:    []*pageTree{wrapper},
	}}
	count, err := s.writeImport(ctx, actor, placements, attTasks)
	if err != nil {
		return ImportReport{}, err
	}
	report.Pages = count
	report.Attachments = len(attTasks)
	cleanIssueFiles(&report) // R7-F36: the report must survive jsonb
	return report, nil
}

// hasHiddenSegment reports whether any path segment starts with a dot:
// .obsidian/ and friends stay out of the import (MD§7).
func hasHiddenSegment(name string) bool {
	for _, seg := range strings.Split(name, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

// addMdNodes folds one archive path into the folder tree; the trailing .md
// of a page file merges into its last segment.
func addMdNodes(nodes *[]*mdNode, segments []string, md *zip.File) {
	node := findMdNode(nodes, segments[0])
	if len(segments) == 1 {
		if md != nil && node.md == nil {
			node.md = md
		}
		return
	}
	addMdNodes(&node.children, segments[1:], md)
}

func findMdNode(nodes *[]*mdNode, name string) *mdNode {
	for _, n := range *nodes {
		if n.name == name {
			return n
		}
	}
	*nodes = append(*nodes, &mdNode{name: name})
	return (*nodes)[len(*nodes)-1]
}

// mdNodesToPages turns the folder tree into page trees, reading each page
// file: front-matter kept as-is, a file whose front-matter does not parse
// imports with the whole file kept as text and is listed (MD§7.1).
func mdNodesToPages(nodes []*mdNode, now time.Time, report *ImportReport) []*pageTree {
	var out []*pageTree
	for _, n := range nodes {
		pg := &pageTree{title: n.name, created: now, updated: now}
		if n.md != nil {
			pg.file = n.md.Name
			text := ""
			dirty := false // R7-F06: NUL / invalid UTF-8 never reach Postgres
			if data, err := readEntry(n.md); err != nil {
				report.Issues = append(report.Issues, ImportIssue{File: n.md.Name, Reason: "unreadable"})
			} else {
				raw := string(data)
				text = cleanText(raw)
				dirty = text != raw
			}
			fm, body := frontmatter.Split(text)
			invalid := false
			if fm != "" {
				if !validUserFrontmatter(fm) { // R7-F06: parsing plus JSON, as the write does
					report.Issues = append(report.Issues,
						ImportIssue{File: n.md.Name, Reason: "invalid front-matter, kept as text"})
					invalid = true
				} else {
					pg.fmRaw = fm
				}
			}
			if invalid {
				// MD§7.1: the whole file is kept as text in the body.
				pg.body = text
			} else if pg.body == "" {
				pg.body = body
			}
			// R7-F06: always clean the fields; raw dirt does not rule out a long title.
			if cleaned := cleanPageFields(pg); cleaned || dirty {
				report.Issues = append(report.Issues, ImportIssue{File: n.md.Name, Reason: "title or content cleaned"})
			}
		} else if cleanPageFields(pg) { // R7-F35: a folder page's only field is its title
			report.Issues = append(report.Issues, ImportIssue{File: n.name, Reason: "title cleaned"})
		}
		for _, child := range n.children {
			pg.children = append(pg.children, mdNodesToPages([]*mdNode{child}, now, report)...)
		}
		out = append(out, pg)
	}
	return out
}

// planMdEmbeds resolves the vault's ![[…]] embeds (MD§7): every file the
// vault carries becomes an attachment with its own id per page and an image
// URL on the importing instance. Files past the upload cap or on the deny
// list are skipped and listed; links the vault does not carry stay as they
// are.
func (s *Service) planMdEmbeds(pages []*pageTree, filesByPath, filesByBase map[string]*zip.File) ([]*attachmentTask, []ImportIssue) {
	var tasks []*attachmentTask
	var issues []ImportIssue
	forEachPageTree(pages, func(pg *pageTree) {
		ids := map[*zip.File]uuid.UUID{} // the entry -> the id this page assigned it
		pg.body = mdEmbedRe.ReplaceAllStringFunc(pg.body, func(match string) string {
			sub := mdEmbedRe.FindStringSubmatch(match)
			target := strings.TrimSpace(strings.Split(sub[1], "|")[0])
			if target == "" {
				return match
			}
			entry := resolveMdFile(filesByPath, filesByBase, target)
			if entry == nil {
				issues = append(issues, ImportIssue{File: target, Reason: "file not found, link left as is"})
				return match
			}
			id, ok := ids[entry]
			if !ok {
				if entry.UncompressedSize64 > uint64(s.files.MaxSize()) {
					issues = append(issues, ImportIssue{File: target, Reason: "oversized, skipped"})
					return match
				}
				head, err := peekEntry(entry, 512)
				if err != nil {
					issues = append(issues, ImportIssue{File: target, Reason: "unreadable, skipped"})
					return match
				}
				if file.DeniedMIME(file.SniffMIME(path.Base(target), head)) {
					issues = append(issues, ImportIssue{File: target, Reason: "denied file type, skipped"})
					return match
				}
				newID, err := uuid.NewV7()
				if err != nil {
					return match
				}
				ids[entry] = newID
				tasks = append(tasks, &attachmentTask{
					id: newID, pageID: pg.newID, filename: path.Base(target), entry: entry,
				})
				id = newID
			}
			name := path.Base(target)
			return "![" + strings.TrimSuffix(name, path.Ext(name)) + "](/api/v1/files/" + id.String() + "/" + name + ")"
		})
	})
	return tasks, issues
}

// resolveMdFile finds an attachment by its embed target: the exact archive
// path first, then the base name. The maps are separate (R7-F23), and the
// base-name map holds only the shortest-path entry, so a shared name resolves
// deterministically instead of by archive order.
func resolveMdFile(filesByPath, filesByBase map[string]*zip.File, target string) *zip.File {
	target = strings.TrimPrefix(strings.TrimSpace(target), "./")
	target = strings.TrimPrefix(target, "/")
	if f, ok := filesByPath[strings.ToLower(target)]; ok {
		return f
	}
	return filesByBase[strings.ToLower(path.Base(target))]
}

// collectMdPageIDs maps a page onto its folder path and its title for the
// link resolution; a title collision keeps the first page of that name. A
// folder without its own .md file carries no path, so it uses its title —
// the folder name (R7-F13).
func collectMdPageIDs(ids map[string]uuid.UUID, pg *pageTree, prefix string) {
	seg := pageBaseName(pg.file)
	if pg.file == "" {
		seg = pg.title
	}
	rel := prefix + seg
	if _, taken := ids[strings.ToLower(rel)]; !taken {
		ids[strings.ToLower(rel)] = pg.newID
	}
	if _, taken := ids[strings.ToLower(pg.title)]; !taken {
		ids[strings.ToLower(pg.title)] = pg.newID
	}
	for _, child := range pg.children {
		collectMdPageIDs(ids, child, rel+"/")
	}
}

// rewriteMdLinks resolves the [[target|alias]] and [[target]] links of an
// imported body (MD§7), by folder path or by file name. Thicket targets (a
// UUID after the bar, MD§3.1) and links the vault does not carry stay as
// they are; both outcomes are counted for the report (API§2.10, R7-F15).
func rewriteMdLinks(body string, ids map[string]uuid.UUID) (string, linkCounts) {
	var counts linkCounts
	if len(ids) == 0 {
		return body, counts
	}
	out := importLinkRe.ReplaceAllStringFunc(body, func(match string) string {
		sub := importLinkRe.FindStringSubmatch(match)
		if sub[1] == "!" {
			return match // the embed pass owns ![[…]]; not a page link
		}
		target, alias, hasAlias := strings.Cut(sub[2], "|")
		// MD§3.1: a UUID after the bar is a Thicket target, and the link
		// already points where it should.
		if hasAlias && isUUIDTarget(alias) {
			counts.unresolved++ // a target this vault cannot resolve by name
			return match
		}
		target = strings.TrimSpace(target)
		if target == "" {
			return match // nothing to point at; not a link
		}
		if !hasAlias && isUUIDTarget(target) { // bare Thicket target (MD§3.1)
			counts.unresolved++
			return match
		}
		newID, ok := resolveMdPage(ids, target)
		if !ok {
			counts.unresolved++ // the vault does not carry this page
			return match
		}
		counts.resolved++
		display := strings.TrimSpace(alias)
		if display == "" {
			display = pageBaseName(strings.SplitN(target, "#", 2)[0])
		}
		return "[[" + display + "|" + newID.String() + "]]"
	})
	return out, counts
}

// isUUIDTarget reports whether the link text reads as a Thicket UUID target
// (the Obsidian disambiguation rule, MD§3.1).
func isUUIDTarget(text string) bool {
	_, err := uuid.Parse(strings.TrimSpace(text))
	return err == nil
}

func resolveMdPage(ids map[string]uuid.UUID, target string) (uuid.UUID, bool) {
	target = strings.TrimPrefix(strings.TrimSpace(target), "./")
	target = strings.TrimPrefix(target, "/")
	// Headings and block references never resolve; the target is the page.
	target = strings.SplitN(target, "#", 2)[0]
	id, ok := ids[strings.ToLower(target)]
	return id, ok
}
