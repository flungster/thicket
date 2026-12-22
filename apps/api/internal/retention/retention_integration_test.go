//go:build integration

package retention_test

// Retention purge (M3-T07a, specs/database.md §12): one test per setting,
// including the 0 = never cases and the attachment blob dedup rule.

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/retention"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

type fixture struct {
	ctx      context.Context
	pool     *pgxpool.Pool
	settings *setting.Service
	blobs    *file.LocalStore
	svc      *retention.Service
	userID   uuid.UUID
	spaceID  uuid.UUID
	nextPos  int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)
	q := db.New(pool)
	user, err := q.CreateUser(ctx, db.CreateUserParams{
		Email: "ann@example.com", Username: "ann", DisplayName: "ann", RoleKey: ref.UserRoleAdmin,
	})
	if err != nil {
		t.Fatal(err)
	}
	space, err := q.CreateSpace(ctx, db.CreateSpaceParams{
		Slug: "notes", Name: "Notes", VisibilityKey: ref.SpaceVisibilityMembers, CreatedBy: user.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.CreateSpaceMember(ctx, db.CreateSpaceMemberParams{
		SpaceID: space.ID, UserID: user.ID, RoleKey: ref.SpaceRoleOwner,
	}); err != nil {
		t.Fatal(err)
	}
	settings := setting.New(q)
	blobs, err := file.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{
		ctx: ctx, pool: pool, settings: settings, blobs: blobs,
		svc:     retention.New(pool, blobs, settings),
		userID:  pgutil.FromUUID(user.ID),
		spaceID: pgutil.FromUUID(space.ID),
	}
}

// run executes the purge handler and decodes its result.
func (f *fixture) run(t *testing.T) retention.PurgeResult {
	t.Helper()
	return f.runPayload(t, "")
}

// runPayload executes the purge handler with a job payload.
func (f *fixture) runPayload(t *testing.T, payload string) retention.PurgeResult {
	t.Helper()
	body, err := f.svc.PurgeHandler(f.ctx, db.New(f.pool), json.RawMessage(payload))
	if err != nil {
		t.Fatal(err)
	}
	var result retention.PurgeResult
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func (f *fixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(f.ctx, query, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(f.ctx, query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// newPage inserts a page and returns its id.
func (f *fixture) newPage(t *testing.T, title string) uuid.UUID {
	t.Helper()
	return f.newPageUnder(t, title, uuid.Nil)
}

// newPageUnder inserts a page, optionally under a parent.
func (f *fixture) newPageUnder(t *testing.T, title string, parent uuid.UUID) uuid.UUID {
	t.Helper()
	f.nextPos++
	params := db.CreatePageParams{
		SpaceID: pgutil.UUID(f.spaceID), Title: title, Position: fmt.Sprintf("a%d", f.nextPos),
		FrontmatterRaw: "", Properties: []byte("{}"), ContentMd: "# " + title,
		CreatedBy: pgutil.UUID(f.userID), UpdatedBy: pgutil.UUID(f.userID),
	}
	if parent != uuid.Nil {
		params.ParentID = pgutil.UUID(parent)
	}
	page, err := db.New(f.pool).CreatePage(f.ctx, params)
	if err != nil {
		t.Fatal(err)
	}
	return pgutil.FromUUID(page.ID)
}

// softDeletePage marks the page deleted N days ago.
func (f *fixture) softDeletePage(t *testing.T, id uuid.UUID, days int) {
	t.Helper()
	f.exec(t, `UPDATE pages SET deleted_at = now() - ($1 || ' days')::interval WHERE id = $2`,
		strconv.Itoa(days), pageIDToBytes(id))
}

type blobRef struct {
	key string
	sha []byte
}

// putBlob stores content and returns its storage key and sha256.
func (f *fixture) putBlob(t *testing.T, content []byte) blobRef {
	t.Helper()
	sha, _, key, err := f.blobs.Put(f.ctx, strings.NewReader(string(content)))
	if err != nil {
		t.Fatal(err)
	}
	shaBytes, err := hex.DecodeString(sha)
	if err != nil {
		t.Fatal(err)
	}
	return blobRef{key: key, sha: shaBytes}
}

// attach links an attachment row to a page.
func (f *fixture) attach(t *testing.T, pageID uuid.UUID, b blobRef) {
	t.Helper()
	f.exec(t, `INSERT INTO attachments (page_id, sha256, mime_type, size_bytes, filename, storage_key)
		VALUES ($1, $2, 'image/png', 4, 'a.png', $3)`, pageIDToBytes(pageID), b.sha, b.key)
}

// revision inserts a page revision aged N days.
func (f *fixture) revision(t *testing.T, pageID uuid.UUID, content string, days int) {
	t.Helper()
	f.exec(t, `INSERT INTO page_revisions (page_id, page_version, title, frontmatter_raw, content_md, author_id, created_at)
		VALUES ($1, 1, 'doc', '', $2, $3, now() - ($4 || ' days')::interval)`,
		pageIDToBytes(pageID), content, pageIDToBytes(f.userID), strconv.Itoa(days))
}

func TestPurgeTrashAgesAndNever(t *testing.T) {
	f := newFixture(t)
	// trash_days defaults to 30: an aged deleted page and its child go.
	old := f.newPage(t, "old")
	child := f.newPageUnder(t, "child", old)
	f.newPage(t, "live")
	f.softDeletePage(t, old, 45)

	// A recent deletion stays until its window passes.
	fresh := f.newPage(t, "fresh")
	f.softDeletePage(t, fresh, 5)

	result := f.run(t)
	if f.count(t, `SELECT count(*) FROM pages WHERE id = $1`, pageIDToBytes(old)) != 0 {
		t.Fatal("aged deleted page survived the purge")
	}
	if f.count(t, `SELECT count(*) FROM pages WHERE id = $1`, pageIDToBytes(child)) != 0 {
		t.Fatal("child of an aged deleted page survived")
	}
	if f.count(t, `SELECT count(*) FROM pages WHERE id = $1 AND deleted_at IS NOT NULL`, pageIDToBytes(fresh)) != 1 {
		t.Fatal("recently deleted page was purged early")
	}
	if result.Counts["pages"] != 2 {
		t.Fatalf("result counts = %v, want pages: 2", result.Counts)
	}

	// 0 = never: even a long-deleted page survives.
	if err := f.settings.Set(f.ctx, "retention.trash_days", 0); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE pages SET deleted_at = now() - interval '60 days' WHERE id = $1`, pageIDToBytes(fresh))
	f.run(t)
	if f.count(t, `SELECT count(*) FROM pages WHERE id = $1 AND deleted_at IS NOT NULL`, pageIDToBytes(fresh)) != 1 {
		t.Fatal("trash_days = 0 must never purge")
	}
}

func TestPurgeTrashBlobsDedup(t *testing.T) {
	f := newFixture(t)
	// Two pages attach the same bytes; blobs are content-addressed.
	shared := f.putBlob(t, []byte("same bytes"))
	only := f.putBlob(t, []byte("unique bytes"))

	purged := f.newPage(t, "purged")
	live := f.newPage(t, "live")
	f.attach(t, purged, shared)
	f.attach(t, live, shared)
	f.attach(t, purged, only)
	f.softDeletePage(t, purged, 45)

	f.run(t)

	// The shared blob survives its live reference; the unique one is gone.
	if _, err := f.blobs.Open(f.ctx, shared.key); err != nil {
		t.Fatalf("shared blob deleted although a live attachment references it: %v", err)
	}
	if _, err := f.blobs.Open(f.ctx, only.key); err == nil {
		t.Fatal("orphaned blob survived the purge")
	}
}

func TestPurgeRevisions(t *testing.T) {
	f := newFixture(t)
	page := f.newPage(t, "doc")
	f.revision(t, page, "one", 40)
	f.revision(t, page, "two", 2)

	// Default revisions_days = 0: keep all.
	f.run(t)
	if f.count(t, `SELECT count(*) FROM page_revisions WHERE page_id = $1`, pageIDToBytes(page)) != 2 {
		t.Fatal("revisions_days = 0 must keep all revisions")
	}

	if err := f.settings.Set(f.ctx, "retention.revisions_days", 1); err != nil {
		t.Fatal(err)
	}
	f.run(t)
	if n := f.count(t, `SELECT count(*) FROM page_revisions WHERE page_id = $1`, pageIDToBytes(page)); n != 1 {
		t.Fatalf("revisions = %d, want 1 (newest kept)", n)
	}
	var content string
	if err := f.pool.QueryRow(f.ctx,
		`SELECT content_md FROM page_revisions WHERE page_id = $1`, pageIDToBytes(page),
	).Scan(&content); err != nil {
		t.Fatal(err)
	}
	if content != "two" {
		t.Fatalf("kept revision = %q, want the newest", content)
	}
}

func TestPurgeSessionsJobsViews(t *testing.T) {
	f := newFixture(t)
	// Defaults: sessions 30, jobs 14, page views 90.
	f.exec(t, `INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, $2, now() - interval '40 days')`,
		pageIDToBytes(f.userID), []byte("stale"))
	f.exec(t, `INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, $2, now() + interval '10 days')`,
		pageIDToBytes(f.userID), []byte("fresh"))
	f.exec(t, `INSERT INTO jobs (job_kind_key, job_status_key, finished_at) VALUES ('PURGE', 'SUCCEEDED', now() - interval '20 days')`)
	f.exec(t, `INSERT INTO jobs (job_kind_key, job_status_key) VALUES ('PURGE', 'QUEUED')`)
	stalePage := f.newPage(t, "stale-view")
	livePage := f.newPage(t, "live")
	f.exec(t, `INSERT INTO page_views (user_id, page_id, viewed_at) VALUES ($1, $2, now() - interval '100 days')`,
		pageIDToBytes(f.userID), pageIDToBytes(stalePage))
	f.exec(t, `INSERT INTO page_views (user_id, page_id) VALUES ($1, $2)`, pageIDToBytes(f.userID), pageIDToBytes(livePage))

	f.run(t)

	if f.count(t, `SELECT count(*) FROM sessions WHERE token_hash = $1`, []byte("stale")) != 0 {
		t.Fatal("expired session survived")
	}
	if f.count(t, `SELECT count(*) FROM sessions WHERE token_hash = $1`, []byte("fresh")) != 1 {
		t.Fatal("live session was purged")
	}
	if f.count(t, `SELECT count(*) FROM jobs WHERE job_kind_key = 'PURGE' AND job_status_key = 'SUCCEEDED'`) != 0 {
		t.Fatal("finished job survived")
	}
	if f.count(t, `SELECT count(*) FROM jobs WHERE job_kind_key = 'PURGE' AND job_status_key = 'QUEUED'`) != 1 {
		t.Fatal("queued job was purged")
	}
	if f.count(t, `SELECT count(*) FROM page_views WHERE viewed_at < now() - interval '95 days'`) != 0 {
		t.Fatal("stale page view survived")
	}
	if f.count(t, `SELECT count(*) FROM page_views WHERE page_id = $1`, pageIDToBytes(livePage)) != 1 {
		t.Fatal("recent page view was purged")
	}
	if f.count(t, `SELECT count(*) FROM page_views WHERE page_id = $1`, pageIDToBytes(stalePage)) != 0 {
		t.Fatal("stale page view row survived on its page")
	}
}

func TestPurgeDeletedRecords(t *testing.T) {
	f := newFixture(t)
	// Default deleted_records_days = 90.
	if err := db.New(f.pool).InsertTag(f.ctx, "old"); err != nil {
		t.Fatal(err)
	}
	var tagID [16]byte
	if err := f.pool.QueryRow(f.ctx, `SELECT id FROM tags WHERE name = 'old'`).Scan(&tagID); err != nil {
		t.Fatal(err)
	}
	page := f.newPage(t, "tagged")
	f.exec(t, `INSERT INTO page_tags (page_id, tag_id) VALUES ($1, $2)`, pageIDToBytes(page), tagID)
	f.exec(t, `UPDATE tags SET deleted_at = now() - interval '100 days' WHERE id = $1`, tagID)
	f.exec(t, `UPDATE space_members SET deleted_at = now() - interval '100 days'
		WHERE user_id = $1 AND space_id = $2`, pageIDToBytes(f.userID), pageIDToBytes(f.spaceID))
	f.exec(t, `INSERT INTO invites (email, role_key, token_hash, created_by, expires_at)
		VALUES ('x@example.com', 'MEMBER', $1, $2, now() + interval '1 day')`,
		[]byte("tok"), pageIDToBytes(f.userID))
	f.exec(t, `UPDATE invites SET deleted_at = now() - interval '100 days'`)
	// A recent deletion stays.
	f.exec(t, `UPDATE space_members SET deleted_at = now() - interval '10 days'
		WHERE user_id = $1 AND space_id = $2`, pageIDToBytes(f.userID), pageIDToBytes(f.spaceID))

	f.run(t)

	if f.count(t, `SELECT count(*) FROM tags WHERE id = $1`, tagID) != 0 {
		t.Fatal("deleted tag survived")
	}
	if f.count(t, `SELECT count(*) FROM page_tags WHERE tag_id = $1`, tagID) != 0 {
		t.Fatal("page_tags rows of a purged tag survived")
	}
	if f.count(t, `SELECT count(*) FROM invites WHERE deleted_at IS NOT NULL`) != 0 {
		t.Fatal("deleted invite survived")
	}
	// The membership re-deleted 10 days ago stays.
	if f.count(t, `SELECT count(*) FROM space_members WHERE deleted_at IS NOT NULL`) != 1 {
		t.Fatal("recently deleted membership was purged or the stale one survived")
	}
}

// pageIDToBytes converts a google UUID to pgx's byte-array UUID shape.
func pageIDToBytes(id uuid.UUID) [16]byte {
	var out [16]byte
	copy(out[:], id[:])
	return out
}

// TestPurgeSubtreeJob is the delete-forever path (specs/api.md §2.7): the job
// payload names one subtree and only that subtree goes, whatever the retention
// windows say about other pages.
func TestPurgeSubtreeJob(t *testing.T) {
	f := newFixture(t)
	target := f.newPage(t, "target")
	child := f.newPageUnder(t, "child", target)
	sibling := f.newPage(t, "sibling")
	f.softDeletePage(t, target, 45)
	f.softDeletePage(t, child, 45)
	f.softDeletePage(t, sibling, 45)

	result := f.runPayload(t, `{"pageId":"`+target.String()+`"}`)

	if f.count(t, `SELECT count(*) FROM pages WHERE id = $1`, pageIDToBytes(target)) != 0 {
		t.Fatal("delete-forever left the page")
	}
	if f.count(t, `SELECT count(*) FROM pages WHERE id = $1`, pageIDToBytes(child)) != 0 {
		t.Fatal("delete-forever left the child")
	}
	if f.count(t, `SELECT count(*) FROM pages WHERE id = $1 AND deleted_at IS NOT NULL`, pageIDToBytes(sibling)) != 1 {
		t.Fatal("delete-forever purged another page's subtree")
	}
	if result.Counts["pages"] != 2 {
		t.Fatalf("result counts = %v, want pages: 2", result.Counts)
	}
}

// TestPurgeSubtreeJobSkipsRestoredPage: a page restored between the enqueue
// and the run is left alone.
func TestPurgeSubtreeJobSkipsRestoredPage(t *testing.T) {
	f := newFixture(t)
	page := f.newPage(t, "doc")
	f.softDeletePage(t, page, 45)
	f.exec(t, `UPDATE pages SET deleted_at = NULL WHERE id = $1`, pageIDToBytes(page))

	f.runPayload(t, `{"pageId":"`+page.String()+`"}`)

	if f.count(t, `SELECT count(*) FROM pages WHERE id = $1`, pageIDToBytes(page)) != 1 {
		t.Fatal("a restored page was purged")
	}
}
