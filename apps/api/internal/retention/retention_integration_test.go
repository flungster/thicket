//go:build integration

package retention_test

// Retention purge (M3-T07a, specs/database.md §12): one test per setting,
// including the 0 = never cases and the attachment blob dedup rule.

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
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
	dataDir  string // <THICKET_DATA_DIR> of the fixture; exports/imports live here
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
	dataDir := t.TempDir()
	blobs, err := file.NewLocalStore(filepath.Join(dataDir, "files"))
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{
		ctx: ctx, pool: pool, settings: settings, blobs: blobs, dataDir: dataDir,
		svc:     retention.New(pool, blobs, settings, dataDir),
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
	err := db.New(f.pool).AgePageDeletion(f.ctx, db.AgePageDeletionParams{
		DeletedAt: pgtype.Timestamptz{Time: time.Now().AddDate(0, 0, -days), Valid: true},
		ID:        pgutil.UUID(id),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// restorePage brings a page back out of the trash.
func (f *fixture) restorePage(t *testing.T, id uuid.UUID) {
	t.Helper()
	if err := db.New(f.pool).RestorePage(f.ctx, pgutil.UUID(id)); err != nil {
		t.Fatal(err)
	}
}

// countPages counts a page row whatever its deletion state.
func (f *fixture) countPages(t *testing.T, id uuid.UUID) int {
	t.Helper()
	n, err := db.New(f.pool).CountPagesByID(f.ctx, pgutil.UUID(id))
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// countTrash counts a page still sitting in the trash.
func (f *fixture) countTrash(t *testing.T, id uuid.UUID) int {
	t.Helper()
	n, err := db.New(f.pool).PurgePageInTrash(f.ctx, pgutil.UUID(id))
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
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
	_, err := db.New(f.pool).CreateAttachment(f.ctx, db.CreateAttachmentParams{
		PageID:     pgutil.UUID(pageID),
		Sha256:     b.sha,
		MimeType:   "image/png",
		SizeBytes:  4,
		Filename:   "a.png",
		StorageKey: b.key,
		CreatedBy:  pgutil.UUID(f.userID),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// revision inserts a page revision aged N days.
func (f *fixture) revision(t *testing.T, pageID uuid.UUID, content string, days int) {
	t.Helper()
	err := db.New(f.pool).InsertAgedPageRevision(f.ctx, db.InsertAgedPageRevisionParams{
		PageID:    pgutil.UUID(pageID),
		ContentMd: content,
		AuthorID:  pgutil.UUID(f.userID),
		CreatedAt: pgtype.Timestamptz{Time: time.Now().AddDate(0, 0, -days), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
}

// countRevisions counts a page's revisions whatever their state.
func (f *fixture) countRevisions(t *testing.T, pageID uuid.UUID) int {
	t.Helper()
	n, err := db.New(f.pool).CountRevisionsByPage(f.ctx, pgutil.UUID(pageID))
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// newestRevisionContent returns the newest revision's content.
func (f *fixture) newestRevisionContent(t *testing.T, pageID uuid.UUID) string {
	t.Helper()
	content, err := db.New(f.pool).NewestRevisionContent(f.ctx, pgtype.UUID{Bytes: pageID, Valid: true})
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// session inserts a session row expiring at the given time.
func (f *fixture) session(t *testing.T, tokenHash string, expiresIn time.Duration) {
	t.Helper()
	err := db.New(f.pool).InsertAgedSession(f.ctx, db.InsertAgedSessionParams{
		UserID:    pgutil.UUID(f.userID),
		TokenHash: []byte(tokenHash),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(expiresIn), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
}

// countSessions counts sessions by token hash whatever their state.
func (f *fixture) countSessions(t *testing.T, tokenHash string) int {
	t.Helper()
	n, err := db.New(f.pool).CountSessionsByTokenHash(f.ctx, []byte(tokenHash))
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// finishedPurgeJob inserts a succeeded PURGE job finished at the given time.
func (f *fixture) finishedPurgeJob(t *testing.T, finishedAgo time.Duration) {
	t.Helper()
	err := db.New(f.pool).InsertFinishedPurgeJob(f.ctx,
		pgtype.Timestamptz{Time: time.Now().Add(-finishedAgo), Valid: true})
	if err != nil {
		t.Fatal(err)
	}
}

// queuedPurgeJob inserts a QUEUED PURGE job.
func (f *fixture) queuedPurgeJob(t *testing.T) {
	t.Helper()
	if err := db.New(f.pool).InsertQueuedPurgeJob(f.ctx); err != nil {
		t.Fatal(err)
	}
}

// countPurgeJobs counts PURGE jobs with the given status.
func (f *fixture) countPurgeJobs(t *testing.T, status ref.JobStatus) int {
	t.Helper()
	n, err := db.New(f.pool).CountPurgeJobsByStatus(f.ctx, status)
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// pageView inserts a page view at the given time.
func (f *fixture) pageView(t *testing.T, pageID uuid.UUID, viewedAt time.Time) {
	t.Helper()
	err := db.New(f.pool).InsertAgedPageView(f.ctx, db.InsertAgedPageViewParams{
		UserID:   pgutil.UUID(f.userID),
		PageID:   pgutil.UUID(pageID),
		ViewedAt: pgtype.Timestamptz{Time: viewedAt, Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
}

// countOldPageViews counts page views older than the cutoff.
func (f *fixture) countOldPageViews(t *testing.T, olderThan time.Duration) int {
	t.Helper()
	n, err := db.New(f.pool).CountOldPageViews(f.ctx,
		pgtype.Timestamptz{Time: time.Now().Add(-olderThan), Valid: true})
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// countPageViews counts a page's views whatever their state.
func (f *fixture) countPageViews(t *testing.T, pageID uuid.UUID) int {
	t.Helper()
	n, err := db.New(f.pool).CountPageViewsByPage(f.ctx, pgutil.UUID(pageID))
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// tagByName finds a tag by name whatever its state.
func (f *fixture) tagByName(t *testing.T, name string) uuid.UUID {
	t.Helper()
	id, err := db.New(f.pool).GetTagByName(f.ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	return pgutil.FromUUID(id)
}

// countTags counts tags whatever their state.
func (f *fixture) countTags(t *testing.T, id uuid.UUID) int {
	t.Helper()
	n, err := db.New(f.pool).CountTagsByID(f.ctx, pgutil.UUID(id))
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// ageTagDeletion marks a tag deleted at the given time.
func (f *fixture) ageTagDeletion(t *testing.T, id uuid.UUID, deletedAgo time.Duration) {
	t.Helper()
	err := db.New(f.pool).AgeTagDeletion(f.ctx, db.AgeTagDeletionParams{
		DeletedAt: pgtype.Timestamptz{Time: time.Now().Add(-deletedAgo), Valid: true},
		ID:        pgutil.UUID(id),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// countPageTags counts a tag's page_tags whatever their state.
func (f *fixture) countPageTags(t *testing.T, tagID uuid.UUID) int {
	t.Helper()
	n, err := db.New(f.pool).CountPageTagsByTag(f.ctx, pgutil.UUID(tagID))
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// pageTag links a page to a tag.
func (f *fixture) pageTag(t *testing.T, pageID uuid.UUID, tagID uuid.UUID) {
	t.Helper()
	err := db.New(f.pool).InsertPageTag(f.ctx, db.InsertPageTagParams{
		PageID: pgutil.UUID(pageID),
		TagID:  pgutil.UUID(tagID),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// ageMembershipDeletion marks a membership deleted at the given time.
func (f *fixture) ageMembershipDeletion(t *testing.T, deletedAgo time.Duration) {
	t.Helper()
	err := db.New(f.pool).AgeMembershipDeletion(f.ctx, db.AgeMembershipDeletionParams{
		DeletedAt: pgtype.Timestamptz{Time: time.Now().Add(-deletedAgo), Valid: true},
		UserID:    pgutil.UUID(f.userID),
		SpaceID:   pgutil.UUID(f.spaceID),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// countDeletedMemberships counts soft-deleted memberships.
func (f *fixture) countDeletedMemberships(t *testing.T) int {
	t.Helper()
	n, err := db.New(f.pool).CountDeletedMemberships(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// invite inserts an invite issued by the fixture's user.
func (f *fixture) invite(t *testing.T, tokenHash string) {
	t.Helper()
	err := db.New(f.pool).InsertInvite(f.ctx, db.InsertInviteParams{
		TokenHash: []byte(tokenHash),
		CreatedBy: pgutil.UUID(f.userID),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// ageAllInvites marks every invite deleted at the given time.
func (f *fixture) ageAllInvites(t *testing.T, deletedAgo time.Duration) {
	t.Helper()
	err := db.New(f.pool).AgeAllInvites(f.ctx,
		pgtype.Timestamptz{Time: time.Now().Add(-deletedAgo), Valid: true})
	if err != nil {
		t.Fatal(err)
	}
}

// countDeletedInvites counts soft-deleted invites.
func (f *fixture) countDeletedInvites(t *testing.T) int {
	t.Helper()
	n, err := db.New(f.pool).CountDeletedInvites(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// user creates a user and returns their id.
func (f *fixture) user(t *testing.T, username string) uuid.UUID {
	t.Helper()
	user, err := db.New(f.pool).CreateUser(f.ctx, db.CreateUserParams{
		Email:       username + "@example.com",
		Username:    username,
		DisplayName: username,
		RoleKey:     ref.UserRoleMember,
	})
	if err != nil {
		t.Fatalf("create user %s: %v", username, err)
	}
	return pgutil.FromUUID(user.ID)
}

// deletedMembership soft-deletes a user's membership in the fixture space.
func (f *fixture) deletedMembership(
	t *testing.T, userID uuid.UUID, role ref.SpaceRole, deletedAgo time.Duration,
) {
	t.Helper()
	err := db.New(f.pool).InsertDeletedSpaceMember(f.ctx, db.InsertDeletedSpaceMemberParams{
		SpaceID:   pgutil.UUID(f.spaceID),
		UserID:    pgutil.UUID(userID),
		RoleKey:   role,
		DeletedAt: pgtype.Timestamptz{Time: time.Now().Add(-deletedAgo), Valid: true},
	})
	if err != nil {
		t.Fatalf("insert deleted membership: %v", err)
	}
}

// countDeletedMembers counts every soft-deleted membership.
func (f *fixture) countDeletedMembers(t *testing.T) int {
	t.Helper()
	n, err := db.New(f.pool).CountDeletedSpaceMembers(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// deletedFavorite soft-deletes a page's favorite for a user.
func (f *fixture) deletedFavorite(
	t *testing.T, userID, pageID uuid.UUID, deletedAgo time.Duration,
) {
	t.Helper()
	err := db.New(f.pool).InsertDeletedFavorite(f.ctx, db.InsertDeletedFavoriteParams{
		UserID:    pgutil.UUID(userID),
		PageID:    pgutil.UUID(pageID),
		Position:  "a0",
		DeletedAt: pgtype.Timestamptz{Time: time.Now().Add(-deletedAgo), Valid: true},
	})
	if err != nil {
		t.Fatalf("insert deleted favorite: %v", err)
	}
}

// countDeletedFavorites counts every soft-deleted favorite.
func (f *fixture) countDeletedFavorites(t *testing.T) int {
	t.Helper()
	n, err := db.New(f.pool).CountDeletedFavorites(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// deletedLink soft-deletes a link from one page to another.
func (f *fixture) deletedLink(
	t *testing.T, from, to uuid.UUID, title string, kind ref.LinkKind,
	deletedAgo time.Duration,
) {
	t.Helper()
	err := db.New(f.pool).InsertDeletedPageLink(f.ctx, db.InsertDeletedPageLinkParams{
		SourcePageID: pgutil.UUID(from),
		TargetPageID: pgutil.UUID(to),
		TargetTitle:  title,
		LinkKindKey:  kind,
		DeletedAt:    pgtype.Timestamptz{Time: time.Now().Add(-deletedAgo), Valid: true},
	})
	if err != nil {
		t.Fatalf("insert deleted link: %v", err)
	}
}

// countDeletedLinks counts every soft-deleted link.
func (f *fixture) countDeletedLinks(t *testing.T) int {
	t.Helper()
	n, err := db.New(f.pool).CountDeletedPageLinks(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// deletedView soft-deletes a page view for a user.
func (f *fixture) deletedView(
	t *testing.T, userID, pageID uuid.UUID, deletedAgo time.Duration,
) {
	t.Helper()
	err := db.New(f.pool).InsertDeletedPageView(f.ctx, db.InsertDeletedPageViewParams{
		UserID:    pgutil.UUID(userID),
		PageID:    pgutil.UUID(pageID),
		ViewedAt:  pgtype.Timestamptz{Time: time.Now().Add(-deletedAgo), Valid: true},
		DeletedAt: pgtype.Timestamptz{Time: time.Now().Add(-deletedAgo), Valid: true},
	})
	if err != nil {
		t.Fatalf("insert deleted view: %v", err)
	}
}

// countDeletedViews counts every soft-deleted page view.
func (f *fixture) countDeletedViews(t *testing.T) int {
	t.Helper()
	n, err := db.New(f.pool).CountDeletedPageViews(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// TestPurgeDeletedRecordsEveryKind checks that a soft-deleted row of each
// kind past the retention window is hard-deleted and one inside it stays
// (specs/database.md §12). Nothing exercised the membership, favorite, link
// or view purge rules before: only tags and invites reached a delete.
func TestPurgeDeletedRecordsEveryKind(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	// Default retention.deleted_records_days = 90.
	stale := 100 * 24 * time.Hour
	fresh := 10 * 24 * time.Hour

	// One row of each kind past the window, one inside it.
	staleUser := f.user(t, "stale")
	freshUser := f.user(t, "fresh")
	f.deletedMembership(t, staleUser, ref.SpaceRoleViewer, stale)
	f.deletedMembership(t, freshUser, ref.SpaceRoleViewer, fresh)

	stalePage := f.newPage(t, "stale")
	freshPage := f.newPage(t, "fresh")
	f.deletedFavorite(t, staleUser, stalePage, stale)
	f.deletedFavorite(t, freshUser, freshPage, fresh)

	f.deletedLink(t, stalePage, freshPage, "Stale", ref.LinkKindWiki, stale)
	f.deletedLink(t, freshPage, stalePage, "Fresh", ref.LinkKindMention, fresh)

	f.deletedView(t, staleUser, stalePage, stale)
	f.deletedView(t, freshUser, freshPage, fresh)

	f.run(t)

	for _, kind := range []struct {
		name  string
		count func(*testing.T) int
	}{
		{"memberships", f.countDeletedMembers},
		{"favorites", f.countDeletedFavorites},
		{"links", f.countDeletedLinks},
		{"views", f.countDeletedViews},
	} {
		if got := kind.count(t); got != 1 {
			t.Errorf("deleted %s: got %d rows left, want the recent one only", kind.name, got)
		}
	}
}

func TestPurgeTrashAgedAndNever(t *testing.T) {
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
	if f.countPages(t, old) != 0 {
		t.Fatal("aged deleted page survived the purge")
	}
	if f.countPages(t, child) != 0 {
		t.Fatal("child of an aged deleted page survived")
	}
	if f.countTrash(t, fresh) != 1 {
		t.Fatal("recently deleted page was purged early")
	}
	if result.Counts["pages"] != 2 {
		t.Fatalf("result counts = %v, want pages: 2", result.Counts)
	}

	// 0 = never: even a long-deleted page survives.
	if err := f.settings.Set(f.ctx, "retention.trash_days", 0); err != nil {
		t.Fatal(err)
	}
	f.softDeletePage(t, fresh, 60)
	f.run(t)
	if f.countTrash(t, fresh) != 1 {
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
	if f.countRevisions(t, page) != 2 {
		t.Fatal("revisions_days = 0 must keep all revisions")
	}

	if err := f.settings.Set(f.ctx, "retention.revisions_days", 1); err != nil {
		t.Fatal(err)
	}
	f.run(t)
	if n := f.countRevisions(t, page); n != 1 {
		t.Fatalf("revisions = %d, want 1 (newest kept)", n)
	}
	if content := f.newestRevisionContent(t, page); content != "two" {
		t.Fatalf("kept revision = %q, want the newest", content)
	}
}

func TestPurgeSessionsJobsViews(t *testing.T) {
	f := newFixture(t)
	// Defaults: sessions 30, jobs 14, page views 90.
	f.session(t, "stale", -40*24*time.Hour)
	f.session(t, "fresh", 10*24*time.Hour)
	f.finishedPurgeJob(t, 20*24*time.Hour)
	f.queuedPurgeJob(t)
	stalePage := f.newPage(t, "stale-view")
	livePage := f.newPage(t, "live")
	f.pageView(t, stalePage, time.Now().AddDate(0, 0, -100))
	f.pageView(t, livePage, time.Now())

	f.run(t)

	if f.countSessions(t, "stale") != 0 {
		t.Fatal("expired session survived")
	}
	if f.countSessions(t, "fresh") != 1 {
		t.Fatal("live session was purged")
	}
	if f.countPurgeJobs(t, ref.JobStatusSucceeded) != 0 {
		t.Fatal("finished job survived")
	}
	if f.countPurgeJobs(t, ref.JobStatusQueued) != 1 {
		t.Fatal("queued job was purged")
	}
	if f.countOldPageViews(t, 95*24*time.Hour) != 0 {
		t.Fatal("stale page view survived")
	}
	if f.countPageViews(t, livePage) != 1 {
		t.Fatal("recent page view was purged")
	}
	if f.countPageViews(t, stalePage) != 0 {
		t.Fatal("stale page view row survived on its page")
	}
}

// R7-F16 / DB§12: a purged job loses its export and upload directories
// (after the delete commits); a missing directory is not an error, and the
// scheduled export folder stays.
func TestPurgeJobsRemovesExportAndUploadFiles(t *testing.T) {
	f := newFixture(t) // defaults: jobs 14 days
	f.finishedPurgeJob(t, 20*24*time.Hour)

	q := db.New(f.pool)
	ids, err := q.PurgeFinishedJobIds(f.ctx, db.PurgeFinishedJobIdsParams{
		FinishedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}, Limit: 500,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 { // the one finished job, nothing else in this database
		t.Fatalf("finished jobs = %d, want 1", len(ids))
	}
	jobDir := pgutil.FromUUID(ids[0]).String()

	exportDir := filepath.Join(f.dataDir, "exports", jobDir)
	if err := os.MkdirAll(exportDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(exportDir, "thicket.zip"), []byte("zip bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	scheduledDir := filepath.Join(f.dataDir, "exports", "scheduled") // must survive untouched
	if err := os.MkdirAll(scheduledDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scheduledDir, "thicket-2026-12-28.zip"), []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	importDir := filepath.Join(f.dataDir, "imports", jobDir) // deliberately absent

	f.run(t) // retention.jobs_days=14 deletes the 20-day-old job

	if f.countPurgeJobs(t, ref.JobStatusSucceeded) != 0 {
		t.Fatal("finished job survived")
	}
	if _, err := os.Stat(exportDir); !os.IsNotExist(err) { // R7-F16: the files go with the job
		t.Fatalf("export directory survived (stat err %v)", err)
	}
	if _, err := os.Stat(importDir); !os.IsNotExist(err) { // missing was not an error either
		t.Fatalf("import directory survived (stat err %v)", err)
	}
	if _, err := os.Stat(filepath.Join(scheduledDir, "thicket-2026-12-28.zip")); err != nil {
		t.Fatalf("scheduled export was touched: %v", err)
	}
}

func TestPurgeDeletedRecords(t *testing.T) {
	f := newFixture(t)
	// Default deleted_records_days = 90.
	if err := db.New(f.pool).InsertTag(f.ctx, "old"); err != nil {
		t.Fatal(err)
	}
	tagID := f.tagByName(t, "old")
	page := f.newPage(t, "tagged")
	f.pageTag(t, page, tagID)
	f.ageTagDeletion(t, tagID, 100*24*time.Hour)
	f.ageMembershipDeletion(t, 100*24*time.Hour)
	f.invite(t, "tok")
	f.ageAllInvites(t, 100*24*time.Hour)
	// A recent deletion stays.
	f.ageMembershipDeletion(t, 10*24*time.Hour)

	f.run(t)

	if f.countTags(t, tagID) != 0 {
		t.Fatal("deleted tag survived")
	}
	if f.countPageTags(t, tagID) != 0 {
		t.Fatal("page_tags rows of a purged tag survived")
	}
	if f.countDeletedInvites(t) != 0 {
		t.Fatal("deleted invite survived")
	}
	// The membership re-deleted 10 days ago stays.
	if f.countDeletedMemberships(t) != 1 {
		t.Fatal("recently deleted membership was purged or the stale one survived")
	}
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

	if f.countPages(t, target) != 0 {
		t.Fatal("delete-forever left the page")
	}
	if f.countPages(t, child) != 0 {
		t.Fatal("delete-forever left the child")
	}
	if f.countTrash(t, sibling) != 1 {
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
	f.restorePage(t, page)

	f.runPayload(t, `{"pageId":"`+page.String()+`"}`)

	if f.countPages(t, page) != 1 {
		t.Fatal("a restored page was purged")
	}
}

// An attachment uploaded to a purged page but still referenced by a
// surviving page is kept and handed to that page (database.md §12).
func TestPurgeTrashKeepsReferencedAttachments(t *testing.T) {
	f := newFixture(t)
	q := db.New(f.pool)
	used := f.putBlob(t, []byte("used elsewhere"))
	purged := f.newPage(t, "purged")
	live := f.newPage(t, "live")
	att, err := q.CreateAttachment(f.ctx, db.CreateAttachmentParams{
		PageID: pgutil.UUID(purged), Sha256: used.sha, MimeType: "image/png",
		SizeBytes: 4, Filename: "a.png", StorageKey: used.key, CreatedBy: pgutil.UUID(f.userID),
	})
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("![a](/api/v1/files/%s/a.png)\n", pgutil.FromUUID(att.ID))
	if _, err := q.UpdatePageContent(f.ctx, db.UpdatePageContentParams{
		ID: pgutil.UUID(live), Title: "live", Properties: []byte("{}"),
		ContentMd: body, UpdatedBy: pgutil.UUID(f.userID), Version: 1,
	}); err != nil {
		t.Fatal(err)
	}
	f.softDeletePage(t, purged, 45)

	f.run(t)

	if n := f.countPages(t, purged); n != 0 {
		t.Fatalf("purged page rows = %d, want 0", n)
	}
	got, err := q.GetAttachment(f.ctx, att.ID)
	if err != nil {
		t.Fatalf("referenced attachment was purged: %v", err)
	}
	if pgutil.FromUUID(got.PageID) != live {
		t.Errorf("attachment page = %s, want the referencing page %s", pgutil.FromUUID(got.PageID), live)
	}
	if _, err := f.blobs.Open(f.ctx, used.key); err != nil {
		t.Errorf("referenced blob deleted: %v", err)
	}
}

// Removed page tags and deleted spaces are soft-deleted rows like any other
// (database.md §12). A space waits until its pages are gone.
func TestPurgeDeletedPageTagsAndSpaces(t *testing.T) {
	f := newFixture(t)
	q := db.New(f.pool)
	page := f.newPage(t, "tagged")
	if err := q.InsertTag(f.ctx, "old"); err != nil {
		t.Fatal(err)
	}
	f.pageTag(t, page, f.tagByName(t, "old"))
	old := time.Now().AddDate(0, 0, -120)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(f.ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string) (n int) {
		t.Helper()
		if err := f.pool.QueryRow(f.ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	exec(`UPDATE page_tags SET deleted_at = $1`, old)
	for _, slug := range []string{"empty", "full"} {
		space, err := q.CreateSpace(f.ctx, db.CreateSpaceParams{
			Slug: slug, Name: slug, VisibilityKey: ref.SpaceVisibilityPrivate, CreatedBy: pgutil.UUID(f.userID),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := q.CreateSpaceMember(f.ctx, db.CreateSpaceMemberParams{
			SpaceID: space.ID, UserID: pgutil.UUID(f.userID), RoleKey: ref.SpaceRoleOwner,
		}); err != nil {
			t.Fatal(err)
		}
		if slug == "full" {
			// Recently trashed, so the trash rule keeps it.
			kept := f.newPage(t, "kept")
			exec(`UPDATE pages SET space_id = $1, deleted_at = now() WHERE id = $2`, space.ID, kept)
		}
		exec(`UPDATE spaces SET deleted_at = $1 WHERE id = $2`, old, space.ID)
	}

	f.run(t)

	if n := count(`SELECT count(*) FROM page_tags`); n != 0 {
		t.Errorf("page_tags = %d, want 0", n)
	}
	if n := count(`SELECT count(*) FROM spaces WHERE slug = 'empty'`); n != 0 {
		t.Errorf("empty deleted space not purged")
	}
	if n := count(`SELECT count(*) FROM spaces WHERE slug = 'full'`); n != 1 {
		t.Errorf("space with a page in the trash was purged")
	}
}

// softDeleted builds the DeletedAt value for a row deleted deletedAgo ago;
// zero = live.
func softDeleted(deletedAgo time.Duration) pgtype.Timestamptz {
	if deletedAgo <= 0 {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: time.Now().Add(-deletedAgo), Valid: true}
}

// collectionSchema inserts a collection schema for a page, soft-deleted
// deletedAgo ago (zero = live).
func (f *fixture) collectionSchema(t *testing.T, pageID uuid.UUID, deletedAgo time.Duration) {
	t.Helper()
	params := db.InsertCollectionSchemaParams{PageID: pgutil.UUID(pageID), DeletedAt: softDeleted(deletedAgo)}
	if err := db.New(f.pool).InsertCollectionSchema(f.ctx, params); err != nil {
		t.Fatal(err)
	}
}

// collectionView inserts a table view for a page, soft-deleted deletedAgo ago
// (zero = live).
func (f *fixture) collectionView(t *testing.T, pageID uuid.UUID, name string, deletedAgo time.Duration) {
	t.Helper()
	params := db.InsertCollectionViewParams{
		CollectionPageID: pgutil.UUID(pageID), Name: name,
		ViewTypeKey: ref.ViewTypeTable, Position: "a0", DeletedAt: softDeleted(deletedAgo),
	}
	if err := db.New(f.pool).InsertCollectionView(f.ctx, params); err != nil {
		t.Fatal(err)
	}
}

// countCollectionSchemas counts a page's schema rows whatever their state.
func (f *fixture) countCollectionSchemas(t *testing.T, pageID uuid.UUID) int {
	t.Helper()
	n, err := db.New(f.pool).CountCollectionSchemasByPage(f.ctx, pgutil.UUID(pageID))
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// countCollectionViews counts a page's view rows whatever their state.
func (f *fixture) countCollectionViews(t *testing.T, pageID uuid.UUID) int {
	t.Helper()
	n, err := db.New(f.pool).CountCollectionViewsByPage(f.ctx, pgutil.UUID(pageID))
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// TestPurgeTrashRemovesCollectionRows checks that purging a page (trash sweep
// or delete-forever, both run purgeSubtree) takes its collection schema and
// views with it; a surviving page's rows stay.
func TestPurgeTrashRemovesCollectionRows(t *testing.T) {
	f := newFixture(t)
	root := f.newPage(t, "collection")
	child := f.newPageUnder(t, "row-page", root)
	f.collectionSchema(t, root, 0)
	f.collectionView(t, root, "Table", 0)
	f.collectionView(t, child, "Child view", 0)
	kept := f.newPage(t, "kept")
	f.collectionSchema(t, kept, 0)
	f.collectionView(t, kept, "Kept view", 0)
	f.softDeletePage(t, root, 45)
	f.softDeletePage(t, child, 45)

	f.run(t)

	if got := f.countCollectionSchemas(t, root); got != 0 {
		t.Errorf("purged page's collection schemas = %d, want 0", got)
	}
	if got := f.countCollectionViews(t, root); got != 0 {
		t.Errorf("purged page's collection views = %d, want 0", got)
	}
	if got := f.countCollectionViews(t, child); got != 0 {
		t.Errorf("purged child's collection views = %d, want 0", got)
	}
	if got := f.countCollectionSchemas(t, kept); got != 1 {
		t.Errorf("kept page's collection schema = %d, want 1", got)
	}
	if got := f.countCollectionViews(t, kept); got != 1 {
		t.Errorf("kept page's collection views = %d, want 1", got)
	}
}

// TestPurgeSubtreeJobRemovesCollectionRows covers the delete-forever path:
// the job payload names one subtree and its collection rows go with it.
func TestPurgeSubtreeJobRemovesCollectionRows(t *testing.T) {
	f := newFixture(t)
	target := f.newPage(t, "collection")
	f.collectionSchema(t, target, 0)
	f.collectionView(t, target, "Table", 0)
	sibling := f.newPage(t, "sibling")
	f.collectionSchema(t, sibling, 0)
	f.softDeletePage(t, target, 45)

	f.runPayload(t, `{"pageId":"`+target.String()+`"}`)

	if got := f.countCollectionSchemas(t, target); got != 0 {
		t.Errorf("delete-forever left %d collection schemas, want 0", got)
	}
	if got := f.countCollectionViews(t, target); got != 0 {
		t.Errorf("delete-forever left %d collection views, want 0", got)
	}
	if got := f.countCollectionSchemas(t, sibling); got != 1 {
		t.Errorf("delete-forever purged another page's schema")
	}
}

// TestPurgeDeletedRecordsRemovesAgedCollectionRows checks which rows survive:
// soft-deleted collection schemas and views older than
// retention.deleted_records_days are hard-deleted; recent ones stay.
func TestPurgeDeletedRecordsRemovesAgedCollectionRows(t *testing.T) {
	f := newFixture(t)
	agedPage := f.newPage(t, "aged")
	freshPage := f.newPage(t, "fresh")
	livePage := f.newPage(t, "live")

	// Default deleted_records_days = 90.
	f.collectionSchema(t, agedPage, 100*24*time.Hour)
	f.collectionView(t, agedPage, "aged", 100*24*time.Hour)
	f.collectionSchema(t, freshPage, 10*24*time.Hour)
	f.collectionView(t, freshPage, "fresh", 10*24*time.Hour)
	f.collectionSchema(t, livePage, 0)
	f.collectionView(t, livePage, "live", 0)

	f.run(t)

	if got := f.countCollectionSchemas(t, agedPage); got != 0 {
		t.Errorf("aged page's collection schemas = %d, want 0", got)
	}
	if got := f.countCollectionViews(t, agedPage); got != 0 {
		t.Errorf("aged page's collection views = %d, want 0", got)
	}
	if got := f.countCollectionSchemas(t, freshPage); got != 1 {
		t.Errorf("fresh page's collection schemas = %d, want 1", got)
	}
	if got := f.countCollectionViews(t, freshPage); got != 1 {
		t.Errorf("fresh page's collection views = %d, want 1", got)
	}
	if got := f.countCollectionSchemas(t, livePage); got != 1 {
		t.Errorf("live page's collection schemas = %d, want 1", got)
	}
	if got := f.countCollectionViews(t, livePage); got != 1 {
		t.Errorf("live page's collection views = %d, want 1", got)
	}
}

// share inserts a live share for a page (M4-T03, DB§6.1).
func (f *fixture) share(t *testing.T, pageID uuid.UUID, token string) {
	t.Helper()
	if _, err := db.New(f.pool).CreateShare(f.ctx, db.CreateShareParams{
		Token: token, PageID: pgutil.UUID(pageID), CreatedBy: pgutil.UUID(f.userID),
	}); err != nil {
		t.Fatal(err)
	}
}

// liveShares counts the live share rows.
func (f *fixture) liveShares(t *testing.T) int {
	t.Helper()
	n, err := db.New(f.pool).CountLiveShares(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// TestPurgeTrashRemovesPublishedPageShares checks that purging a page takes
// its shares (and its subtree's) with it, shares before pages (DB§12).
func TestPurgeTrashRemovesPublishedPageShares(t *testing.T) {
	f := newFixture(t)
	root := f.newPage(t, "published")
	child := f.newPageUnder(t, "sub", root)
	f.share(t, root, "tok-root")
	f.share(t, child, "tok-child")
	kept := f.newPage(t, "kept")
	f.share(t, kept, "tok-kept")
	f.softDeletePage(t, root, 45)
	f.softDeletePage(t, child, 45)

	f.run(t)

	if got := f.liveShares(t); got != 1 {
		t.Fatalf("live shares = %d, want only the kept page's share", got)
	}
}

// TestPurgeDeletedRecordsRemovesAgedShares checks the aged sweep for shares:
// unpublished (soft-deleted) shares older than retention.deleted_records_days
// are hard-deleted; recent ones stay.
func TestPurgeDeletedRecordsRemovesAgedShares(t *testing.T) {
	f := newFixture(t)
	// One live share per page (DB§6.1), so the two shares live on two pages.
	old := f.newPage(t, "doc-old")
	fresh := f.newPage(t, "doc-fresh")
	f.share(t, old, "unpublished-old")
	f.share(t, fresh, "unpublished-fresh")
	// Unpublish both by hand, then age one past the 90-day window.
	if err := db.New(f.pool).AgeShareDeletion(f.ctx, db.AgeShareDeletionParams{
		DeletedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
		Token:     "unpublished-fresh",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.New(f.pool).AgeShareDeletion(f.ctx, db.AgeShareDeletionParams{
		DeletedAt: pgtype.Timestamptz{Time: time.Now().AddDate(0, 0, -100), Valid: true},
		Token:     "unpublished-old",
	}); err != nil {
		t.Fatal(err)
	}

	f.run(t)

	n, err := db.New(f.pool).CountDeletedShares(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("soft-deleted shares = %d, want the recent one only", n)
	}
}
