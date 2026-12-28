//go:build integration

package transfer_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/testdb"
	"github.com/flungster/thicket/apps/api/internal/transfer"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden export manifest")

// frozenAt is stamped over every fixture timestamp so the golden manifest
// stays stable across runs.
const frozenAt = "2026-01-02T03:04:05Z"

var uuidRe = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// entry is one ZIP member in the golden manifest.
type entry struct {
	Name       string `json:"name"`
	Content    string `json:"content,omitempty"`
	ContentB64 string `json:"contentB64,omitempty"`
}

type manifest struct {
	Entries []entry `json:"entries"`
}

type fixture struct {
	pool     *db.Queries
	exporter *transfer.Exporter
	store    file.BlobStore // attachment fixtures (R7-F02) write blobs through it
	spaceID  uuid.UUID
	pages    map[string]uuid.UUID
	attPNG   string // attachment id of the referenced PNG
}

// newAttachment stores content in the fixture's blob store and creates its row, owned by pageID.
func (f *fixture) newAttachment(t *testing.T, ctx context.Context, pageID pgtype.UUID, content, mime, name string) string {
	t.Helper()
	sha, size, key, err := f.store.Put(ctx, bytes.NewReader([]byte(content)))
	if err != nil {
		t.Fatal(err)
	}
	row, err := f.pool.CreateAttachment(ctx, db.CreateAttachmentParams{
		PageID: pageID, Sha256: []byte(sha), MimeType: mime, SizeBytes: size,
		Filename: name, StorageKey: key,
	})
	if err != nil {
		t.Fatal(err)
	}
	return pgutil.FromUUID(row.ID).String()
}

func setup(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)
	q := db.New(pool)

	store, err := file.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{pool: q, store: store, pages: map[string]uuid.UUID{}}
	f.exporter = transfer.New(pool, store, "", "")

	homelab, err := q.CreateSpace(ctx, db.CreateSpaceParams{
		Slug: "homelab", Name: "Homelab",
		Description: pgutil.Text("Homelab notes"), Icon: pgutil.Text("🏠"),
		VisibilityKey: ref.SpaceVisibilityPrivate,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.spaceID = pgutil.FromUUID(homelab.ID)
	zeta, err := q.CreateSpace(ctx, db.CreateSpaceParams{
		Slug: "zeta", Name: "Zeta", VisibilityKey: ref.SpaceVisibilityPrivate,
	})
	if err != nil {
		t.Fatal(err)
	}

	create := func(space uuid.UUID, name, title, position string, parent *uuid.UUID, content, fm string) uuid.UUID {
		t.Helper()
		var parentID pgtype.UUID
		if parent != nil {
			parentID = pgutil.UUID(*parent)
		}
		row, err := q.CreatePage(ctx, db.CreatePageParams{
			SpaceID: pgutil.UUID(space), ParentID: parentID, Position: position,
			Title: title, FrontmatterRaw: fm, Properties: []byte(`{}`), ContentMd: content,
		})
		if err != nil {
			t.Fatalf("create page %q: %v", title, err)
		}
		id := pgutil.FromUUID(row.ID)
		f.pages[name] = id
		return id
	}

	// Root pages in position order: a name clash (A/B vs A:B), an empty
	// title, a reserved layout name and a collection.
	getting := create(f.spaceID, "getting", "Getting Started", "a", nil, "tmp", "tags:\n  - guide\n")
	create(f.spaceID, "ab1", "A/B", "b", nil, "slash title", "")
	create(f.spaceID, "ab2", "A:B", "c", nil, "colon title", "")
	create(f.spaceID, "empty", " ", "d", nil, "blank title", "")
	create(f.spaceID, "reserved", "_attachments", "e", nil, "reserved name", "")
	tasks := create(f.spaceID, "tasks", "Tasks", "f", nil, "Rows below.", "")
	create(pgutil.FromUUID(zeta.ID), "zed", "Zed", "a", nil, "Zeta page", "")

	second := create(f.spaceID, "second", "Second Page", "a", &getting, "tmp", "")
	deep := create(f.spaceID, "deep", "Deep One", "a", &second, "tmp", "")
	create(f.spaceID, "sub", "Sub: folder*name", "b", &getting, "odd characters in a name", "")

	// Attachments referenced by page content; each is owned by the live
	// homelab page that uses it (R7-F02 requires an owning live page).
	pngID := f.newAttachment(t, ctx, pgutil.UUID(getting), "\x89PNG\r\n\x1a\n-fixture-bytes", "image/png", "diagram.png")
	txtID := f.newAttachment(t, ctx, pgutil.UUID(deep), "label notes", "text/plain", "notes.txt")
	f.attPNG = pngID

	// Cross-linking content and the attachment references.
	setContent(t, q, getting, "🚀", "tags:\n  - guide\n",
		"See [[Second Page|"+second.String()+"]], [[Nobody Here]], [[note|alias text]] and "+
			"![[Second Page|"+second.String()+"]].\n\n![diagram](/api/v1/files/"+pngID+"/diagram.png)\n")
	setContent(t, q, second, "", "",
		"Back to [[Getting Started|"+getting.String()+"]].\n")
	setContent(t, q, deep, "", "",
		"[[Getting Started|"+getting.String()+"]]\n\n[notes](/api/v1/files/"+txtID+"/notes.txt)\n")

	// The Tasks collection: schema, one view, two rows.
	if _, err := pool.Exec(ctx, `UPDATE pages SET is_collection = true WHERE id = $1`, pgutil.UUID(tasks)); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateCollectionSchema(ctx, db.CreateCollectionSchemaParams{
		PageID: pgutil.UUID(tasks),
		Schema: []byte(`{"properties":{"Priority":{"type":"SELECT","options":["low","high"]}}}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateCollectionView(ctx, db.CreateCollectionViewParams{
		CollectionPageID: pgutil.UUID(tasks), Name: "All",
		ViewTypeKey: ref.ViewTypeTable, Position: "a", Definition: []byte(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	create(f.spaceID, "row1", "Ship racks", "a", &tasks, "", "Due: 2026-01-15\nPriority: high\nDone: false\n")
	create(f.spaceID, "row2", "Cable labels", "b", &tasks, "", "Priority: low\n")

	// Freeze every timestamp so the golden manifest is deterministic; the
	// preserve flag keeps the updated_at trigger from resetting it. The
	// transaction keeps the setting from leaking back to the pool.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SET LOCAL thicket.preserve_updated_at = on`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE pages SET created_at = $1, updated_at = $1 WHERE deleted_at IS NULL`, frozenAt); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return f
}

func setContent(t *testing.T, q *db.Queries, id uuid.UUID, icon, fm, content string) {
	t.Helper()
	title := titleOf(t, q, id)
	if _, err := q.UpdatePageContent(context.Background(), db.UpdatePageContentParams{
		ID: pgutil.UUID(id), Title: title, Icon: pgutil.Text(icon),
		FrontmatterRaw: fm, Properties: []byte(`{}`), ContentMd: content, Version: 1,
	}); err != nil {
		t.Fatalf("set content: %v", err)
	}
}

func titleOf(t *testing.T, q *db.Queries, id uuid.UUID) string {
	t.Helper()
	row, err := q.GetPage(context.Background(), pgutil.UUID(id))
	if err != nil {
		t.Fatal(err)
	}
	return row.Title
}

// zipEntries returns the ZIP's members: names in order, with their raw bytes.
func zipEntries(t *testing.T, path string) []entry {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	out := make([]entry, 0, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		e := entry{Name: f.Name}
		if strings.Contains(f.Name, "/_attachments/") {
			e.ContentB64 = base64.StdEncoding.EncodeToString(data)
		} else {
			e.Content = string(data)
		}
		out = append(out, e)
	}
	return out
}

// normalize blanks out the run-specific ids (attachment entry names and
// link targets) so the golden manifest stays comparable across runs.
func normalize(entries []entry) manifest {
	m := manifest{Entries: make([]entry, 0, len(entries))}
	for _, e := range entries {
		m.Entries = append(m.Entries, entry{
			Name:       uuidRe.ReplaceAllString(e.Name, "<uuid>"),
			Content:    uuidRe.ReplaceAllString(e.Content, "<uuid>"),
			ContentB64: e.ContentB64,
		})
	}
	return m
}

func exportWorkspace(t *testing.T, f *fixture, outDir string) []entry {
	t.Helper()
	path, err := f.exporter.ExportMarkdown(context.Background(), transfer.Options{
		Scope: ref.ExportScopeWorkspace, OutDir: outDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	return zipEntries(t, path)
}

// TestGoldenWorkspaceExport is the M6-T01b2 acceptance test: a fixture
// workspace export matches the golden manifest, and a second run produces
// the same members with the same content — the ZIP bytes differ only in the
// entry timestamps.
func TestGoldenWorkspaceExport(t *testing.T) {
	t.Parallel()
	f := setup(t)

	got := exportWorkspace(t, f, t.TempDir())
	goldenPath := filepath.Join("testdata", "golden", "workspace-export.json")
	if *updateGolden {
		data, err := json.MarshalIndent(normalize(got), "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenPath, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wantData, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	var want manifest
	if err := json.Unmarshal(wantData, &want); err != nil {
		t.Fatal(err)
	}
	if gotNorm := normalize(got); !reflect.DeepEqual(gotNorm, want) {
		t.Errorf("export does not match the golden manifest:\ngot  %s\nwant %s", mustJSON(gotNorm), mustJSON(want))
	}

	// Stability: the second export has the same members in the same order
	// with the same content.
	again := exportWorkspace(t, f, t.TempDir())
	if !reflect.DeepEqual(got, again) {
		t.Errorf("two runs differ:\n%s\n%s", mustJSON(got), mustJSON(again))
	}
}

func mustJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func TestPageScopeExport(t *testing.T) {
	t.Parallel()
	f := setup(t)

	path, err := f.exporter.ExportMarkdown(context.Background(), transfer.Options{
		Scope: ref.ExportScopePage, PageID: f.pages["second"], OutDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	m := normalize(zipEntries(t, path))
	var names []string
	for _, e := range m.Entries {
		names = append(names, e.Name)
	}
	wantNames := []string{"export/Homelab/_space.yaml", "export/Homelab/Second Page.md"}
	if !reflect.DeepEqual(names, wantNames) {
		t.Fatalf("entries = %v, want %v", names, wantNames)
	}
	content := m.Entries[1].Content
	for _, want := range []string{"thicket:", "  order: 1\n", "Back to [[Getting Started|<uuid>]]."} {
		if !strings.Contains(content, want) {
			t.Errorf("page file missing %q:\n%s", want, content)
		}
	}
}

func TestPageTreeScopeExport(t *testing.T) {
	t.Parallel()
	f := setup(t)

	path, err := f.exporter.ExportMarkdown(context.Background(), transfer.Options{
		Scope: ref.ExportScopePageTree, PageID: f.pages["getting"], OutDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range normalize(zipEntries(t, path)).Entries {
		names = append(names, e.Name)
	}
	wantNames := []string{
		"export/Homelab/_space.yaml",
		"export/Homelab/Getting Started.md",
		"export/Homelab/Getting Started/Second Page.md",
		"export/Homelab/Getting Started/Second Page/Deep One.md",
		"export/Homelab/Getting Started/Sub- folder-name.md",
		// Both attachments are referenced by pages inside the tree.
		"export/_attachments/<uuid>-diagram.png",
		"export/_attachments/<uuid>-notes.txt",
	}
	if !reflect.DeepEqual(names, wantNames) {
		t.Errorf("entries = %v, want %v", names, wantNames)
	}
}

func TestSpaceScopeRelativeLinks(t *testing.T) {
	t.Parallel()
	f := setup(t)

	path, err := f.exporter.ExportMarkdown(context.Background(), transfer.Options{
		Scope: ref.ExportScopeSpace, SpaceID: f.spaceID,
		LinkStyle: transfer.LinkStyleRelative, OutDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]string{}
	for _, e := range zipEntries(t, path) {
		byName[e.Name] = e.Content
	}

	// A sibling inside the parent's folder climbs one level out.
	if !strings.Contains(byName["export/Homelab/Getting Started/Second Page.md"],
		"Back to [Getting Started](../Getting%20Started.md).") {
		t.Errorf("sibling link not converted:\n%s", byName["export/Homelab/Getting Started/Second Page.md"])
	}
	// A two-levels-down link and its attachment both climb out of the folders.
	deep := byName["export/Homelab/Getting Started/Second Page/Deep One.md"]
	if !strings.Contains(deep, "[Getting Started](../../Getting%20Started.md)") {
		t.Errorf("deep link not converted:\n%s", deep)
	}
	if !strings.Contains(deep, "](../../../_attachments/") || !strings.Contains(deep, "-notes.txt)") {
		t.Errorf("attachment not rewritten:\n%s", deep)
	}
	// Unresolved and alias links stay wiki syntax.
	getting := byName["export/Homelab/Getting Started.md"]
	if !strings.Contains(getting, "[[Nobody Here]]") || !strings.Contains(getting, "[[note|alias text]]") {
		t.Errorf("unresolvable links changed:\n%s", getting)
	}
	// Embeds stay wiki syntax even when resolvable.
	if !strings.Contains(getting, "![[Second Page|") {
		t.Errorf("embed converted:\n%s", getting)
	}
	// The attachment embed was rewritten to the _attachments directory.
	if !strings.Contains(getting, "](../_attachments/") || !strings.Contains(getting, "-diagram.png)") {
		t.Errorf("attachment embed not rewritten:\n%s", getting)
	}
}

// TestExportAttachmentAccess (R7-F02): an attachment outside the exported
// spaces is included only when its owning live page's space is readable by
// the requester; otherwise it behaves like a missing one. Attachments of
// trashed pages are never exported.
func TestExportAttachmentAccess(t *testing.T) {
	t.Parallel()
	f := setup(t)
	ctx := context.Background()

	zetaID, err := f.pool.GetPageSpaceID(ctx, pgutil.UUID(f.pages["zed"]))
	if err != nil {
		t.Fatal(err)
	}

	member := func(spaceID uuid.UUID, u auth.User, role ref.SpaceRole) {
		t.Helper()
		if err := f.pool.CreateSpaceMember(ctx, db.CreateSpaceMemberParams{
			SpaceID: pgutil.UUID(spaceID), UserID: pgutil.UUID(u.ID), RoleKey: role,
		}); err != nil {
			t.Fatal(err)
		}
	}

	newUser := func(username string) auth.User {
		t.Helper()
		row, err := f.pool.CreateUser(ctx, db.CreateUserParams{
			Email: username + "@example.com", Username: username, DisplayName: username,
			RoleKey: ref.UserRoleMember,
		})
		if err != nil {
			t.Fatal(err)
		}
		return auth.ToUser(row)
	}

	// bob reads only zeta; alice also views homelab.
	bob := newUser("bob")
	member(pgutil.FromUUID(zetaID), bob, ref.SpaceRoleViewer)
	alice := newUser("alice")
	member(f.spaceID, alice, ref.SpaceRoleViewer)

	secret := f.newAttachment(t, ctx, pgutil.UUID(f.pages["getting"]), "secret-bytes", "text/plain", "secret.txt") // homelab
	open := f.newAttachment(t, ctx, pgutil.UUID(f.pages["zed"]), "open-bytes", "text/plain", "open.txt")           // zeta

	// The attachment whose owning page is trashed: it must never be exported.
	row, err := f.pool.CreatePage(ctx, db.CreatePageParams{
		SpaceID: zetaID, Position: "b", Title: "Ghost", Properties: []byte(`{}`), ContentMd: "",
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := f.pool.SoftDeletePages(ctx, db.SoftDeletePagesParams{
		Column1: []pgtype.UUID{row.ID}, DeletedAt: pgutil.TimestamptzPtr(&now),
	}); err != nil {
		t.Fatal(err)
	}
	trashed := f.newAttachment(t, ctx, row.ID, "trashed-bytes", "text/plain", "ghost.txt")

	setContent(t, f.pool, f.pages["zed"], "", "",
		"![secret](/api/v1/files/"+secret+"/secret.txt)\n\n"+
			"![open](/api/v1/files/"+open+"/open.txt)\n\n"+
			"[ghost file](/api/v1/files/"+trashed+"/ghost.txt)\n")

	exportZip := func(requester auth.User) ([]entry, string) {
		t.Helper()
		path, err := f.exporter.ExportMarkdown(ctx, transfer.Options{
			Scope: ref.ExportScopePage, PageID: f.pages["zed"], Requester: requester, OutDir: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		entries := zipEntries(t, path)
		var md string
		for _, e := range entries {
			if strings.HasSuffix(e.Name, "/Zed.md") {
				md = e.Content
			}
		}
		return entries, md
	}

	hasFile := func(entries []entry, name string) bool {
		for _, e := range entries {
			if strings.Contains(e.Name, name) && !strings.HasSuffix(e.Name, ".md") {
				return true
			}
		}
		return false
	}

	t.Run("bob lacks homelab access", func(t *testing.T) {
		entries, md := exportZip(bob)
		if hasFile(entries, "-secret.txt") || hasFile(entries, "-ghost.txt") {
			t.Errorf("bob's export holds files he may not read: %v", entries)
		}
		if !hasFile(entries, "-open.txt") {
			t.Errorf("bob's export lost the attachment of his own space: %v", entries)
		}
		for _, want := range []string{"/api/v1/files/" + secret, "/api/v1/files/" + trashed} {
			if !strings.Contains(md, want) {
				t.Errorf("refused attachment link rewritten anyway:\n%s", md)
			}
		}
		if !strings.Contains(md, "../_attachments/") || !strings.Contains(md, "-open.txt)") {
			t.Errorf("allowed attachment not rewritten:\n%s", md)
		}
	})

	t.Run("alice reads homelab too", func(t *testing.T) {
		entries, _ := exportZip(alice)
		if !hasFile(entries, "-secret.txt") {
			t.Errorf("alice's export lost the readable attachment: %v", entries)
		}
		if hasFile(entries, "-ghost.txt") {
			t.Errorf("trashed-page attachment exported: %v", entries)
		}
	})

	t.Run("html embeds only allowed images", func(t *testing.T) {
		path, err := f.exporter.ExportHTML(ctx, transfer.Options{
			Scope: ref.ExportScopePage, PageID: f.pages["zed"], Requester: bob, OutDir: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		html := string(data)
		if !strings.Contains(html, "data:text/plain;base64,b3Blbi1ieXRlcw==") {
			t.Errorf("allowed image not embedded:\n%s", html)
		}
		if strings.Contains(html, "c2VjcmV0LWJ5dGVz") || strings.Contains(html, "dHJhc2hlZC1ieXRlcw==") {
			t.Errorf("refused or trashed attachment embedded:\n%s", html)
		}
		if !strings.Contains(html, "/api/v1/files/"+secret+"/secret.txt") {
			t.Errorf("refused image URL not left in place:\n%s", html)
		}
	})
}
