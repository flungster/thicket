//go:build integration

package page_test

// Page revisions (M3-T04, specs/database.md §5.1): the coalescing rule for
// one author's burst, a new revision after the window or by another author,
// the front-matter-only update from a properties PATCH, and a restore being
// a normal save.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/keyset"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// revisionList returns the live revisions of a page, newest first.
func revisionList(t *testing.T, pool *pgxpool.Pool, ctx context.Context, pageID uuid.UUID) []db.ListPageRevisionsRow {
	t.Helper()
	// A null cursor starts at the newest revision (specs/api.md §1.3).
	rows, err := db.New(pool).ListPageRevisions(ctx, db.ListPageRevisionsParams{
		PageID:    pgutil.UUID(pageID),
		LimitRows: int32(keyset.MaxLimit),
	})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// backdateRevisions ages every revision of a page past the coalescing window.
func backdateRevisions(t *testing.T, pool *pgxpool.Pool, pageID uuid.UUID) {
	t.Helper()
	err := db.New(pool).BackdatePageRevisions(context.Background(),
		db.BackdatePageRevisionsParams{
			CreatedAt: pgtype.Timestamptz{Time: time.Now().Add(-11 * time.Minute), Valid: true},
			PageID:    pgutil.UUID(pageID),
		})
	if err != nil {
		t.Fatal(err)
	}
}

// ageLatestRevision sets the newest revision's created_at to the given offset
// into the past, so distinct saves land in a deterministic order (the cursor
// tiebreaks on id).
func ageLatestRevision(t *testing.T, pool *pgxpool.Pool, pageID uuid.UUID, offset time.Duration) {
	t.Helper()
	err := db.New(pool).AgeLatestPageRevision(context.Background(),
		db.AgeLatestPageRevisionParams{
			CreatedAt: pgtype.Timestamptz{Time: time.Now().Add(-offset), Valid: true},
			PageID:    pgutil.UUID(pageID),
		})
	if err != nil {
		t.Fatal(err)
	}
}

func savePage(t *testing.T, svc *page.Service, actor auth.User, id uuid.UUID, version int, content string) page.Page {
	t.Helper()
	p, err := svc.Update(context.Background(), actor, id, version, page.UpdateInput{
		Title: "Doc", ContentMD: content,
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRevisionCoalescing(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Doc"})
	if err != nil {
		t.Fatal(err)
	}

	// A burst by one author coalesces into one revision with the latest state.
	p = savePage(t, svc, actor, p.ID, p.Version, "one\n")
	p = savePage(t, svc, actor, p.ID, p.Version, "two\n")
	p = savePage(t, svc, actor, p.ID, p.Version, "three\n")

	revisions := revisionList(t, pool, ctx, p.ID)
	if len(revisions) != 1 {
		t.Fatalf("revisions = %d, want 1 (coalesced burst)", len(revisions))
	}
	if revisions[0].ContentMd != "three\n" || revisions[0].PageVersion != int32(p.Version) {
		t.Fatalf("revision = %q v%d, want %q v%d", revisions[0].ContentMd, revisions[0].PageVersion, "three\n", p.Version)
	}
	if revisions[0].Title != "Doc" || pgutil.FromUUID(revisions[0].AuthorID) != actor.ID {
		t.Fatalf("revision title/author wrong: %+v", revisions[0])
	}

	// After the window passes, the next save starts a new revision.
	backdateRevisions(t, pool, p.ID)
	p = savePage(t, svc, actor, p.ID, p.Version, "four\n")
	if revisions = revisionList(t, pool, ctx, p.ID); len(revisions) != 2 {
		t.Fatalf("revisions = %d, want 2 after the window", len(revisions))
	}

	// A different author never coalesces into someone else's revision.
	other := secondUser(t, pool, "bo")
	if err := db.New(pool).CreateSpaceMember(ctx, db.CreateSpaceMemberParams{
		SpaceID: pgutil.UUID(spaceID),
		UserID:  pgutil.UUID(other.ID),
		RoleKey: ref.SpaceRoleEditor,
	}); err != nil {
		t.Fatal(err)
	}
	savePage(t, svc, other, p.ID, p.Version, "five\n")
	if revisions = revisionList(t, pool, ctx, p.ID); len(revisions) != 3 {
		t.Fatalf("revisions = %d, want 3 after another author saves", len(revisions))
	}
}

// A properties PATCH updates the coalesced revision's front-matter only.
func TestRevisionOnPropertiesPatch(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Doc"})
	if err != nil {
		t.Fatal(err)
	}
	p = savePage(t, svc, actor, p.ID, p.Version, "body\n")
	p, err = svc.UpdateProperties(ctx, actor, p.ID, p.Version,
		map[string]any{"status": "draft"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	revisions := revisionList(t, pool, ctx, p.ID)
	if len(revisions) != 1 {
		t.Fatalf("revisions = %d, want 1", len(revisions))
	}
	if revisions[0].FrontmatterRaw != "status: draft\n" {
		t.Fatalf("revision front-matter = %q", revisions[0].FrontmatterRaw)
	}
	if revisions[0].ContentMd != "body\n" || revisions[0].Title != "Doc" {
		t.Fatalf("revision content/title changed: %q / %q", revisions[0].ContentMd, revisions[0].Title)
	}
}

// Restoring an older revision is a normal save: a new version, coalesced or
// not, with the restored content.
func TestRevisionRestoreIsASave(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Doc"})
	if err != nil {
		t.Fatal(err)
	}
	p = savePage(t, svc, actor, p.ID, p.Version, "old\n")
	backdateRevisions(t, pool, p.ID)
	older := revisionList(t, pool, ctx, p.ID)[0]
	p = savePage(t, svc, actor, p.ID, p.Version, "new\n")

	// "Restore": PUT the older revision's content back.
	restored := savePage(t, svc, actor, p.ID, p.Version, older.ContentMd)
	if restored.Version <= p.Version {
		t.Fatalf("restore should bump the version: %d -> %d", p.Version, restored.Version)
	}
	if restored.ContentMD != older.ContentMd {
		t.Fatalf("restored content = %q", restored.ContentMD)
	}
	if revisions := revisionList(t, pool, ctx, restored.ID); len(revisions) != 2 {
		t.Fatalf("revisions = %d, want 2 (burst coalesced onto the aged row)", len(revisions))
	}
}

// Listing (M3-T05a): newest first, cursor-paged, with version and author on
// every summary.
func TestRevisionListingAndCursor(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Doc"})
	if err != nil {
		t.Fatal(err)
	}
	p = savePage(t, svc, actor, p.ID, p.Version, "one\n")
	ageLatestRevision(t, pool, p.ID, 30*time.Minute)
	p = savePage(t, svc, actor, p.ID, p.Version, "two\n")
	ageLatestRevision(t, pool, p.ID, 20*time.Minute)
	p = savePage(t, svc, actor, p.ID, p.Version, "three\n")

	first, next, err := svc.ListRevisions(ctx, actor, p.ID, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || next == "" {
		t.Fatalf("first page = %d items, next %q; want 2 items and a cursor", len(first), next)
	}
	full, err := svc.GetRevision(ctx, actor, p.ID, first[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if full.ContentMD != "three\n" || full.FrontmatterRaw != "" {
		t.Fatalf("newest revision = %q", full.ContentMD)
	}
	if first[0].Author == nil || first[0].Author.DisplayName != "ann" {
		t.Fatalf("newest revision author = %+v, want ann", first[0].Author)
	}
	if first[0].PageVersion != p.Version {
		t.Fatalf("newest revision version = %d, want %d", first[0].PageVersion, p.Version)
	}

	rest, next2, err := svc.ListRevisions(ctx, actor, p.ID, 2, next)
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 1 || next2 != "" {
		t.Fatalf("second page = %d items, next %q; want 1 item and no cursor", len(rest), next2)
	}
	older, err := svc.GetRevision(ctx, actor, p.ID, rest[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if older.ContentMD != "one\n" {
		t.Fatalf("oldest revision = %q, want %q", older.ContentMD, "one\n")
	}
}

// Permissions (M3-T05a): a user who cannot read the page gets ErrNotFound
// from every revision call, and a revision of another page is ErrNotFound.
func TestRevisionVisibility(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Doc"})
	if err != nil {
		t.Fatal(err)
	}
	p = savePage(t, svc, actor, p.ID, p.Version, "body\n")
	other := secondUser(t, pool, "bo")
	otherPage, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Elsewhere"})
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := svc.ListRevisions(ctx, other, p.ID, 10, ""); !errors.Is(err, page.ErrNotFound) {
		t.Fatalf("outsider listing: %v, want ErrNotFound", err)
	}
	revs, _, err := svc.ListRevisions(ctx, actor, p.ID, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	otherRevs, _, err := svc.ListRevisions(ctx, actor, otherPage.ID, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(otherRevs) != 0 {
		t.Fatalf("unsaved page has %d revisions", len(otherRevs))
	}
	if _, err := svc.GetRevision(ctx, actor, otherPage.ID, revs[0].ID); !errors.Is(err, page.ErrNotFound) {
		t.Fatalf("revision of another page: %v, want ErrNotFound", err)
	}
	if _, err := svc.RestoreRevision(ctx, other, p.ID, revs[0].ID, p.Version); !errors.Is(err, page.ErrNotFound) {
		t.Fatalf("outsider restore: %v, want ErrNotFound", err)
	}
}

// Restore (M3-T05a): restoring an older revision is a normal save — content
// reverts, the page's current title and front-matter stay, the version bumps
// and a revision is recorded (specs/database.md §5.1).
func TestRestoreRevisionIsASave(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Doc"})
	if err != nil {
		t.Fatal(err)
	}
	p = savePage(t, svc, actor, p.ID, p.Version, "old\n")
	backdateRevisions(t, pool, p.ID)
	p = savePage(t, svc, actor, p.ID, p.Version, "new\n")
	p, err = svc.Update(ctx, actor, p.ID, p.Version, page.UpdateInput{
		Title: "Renamed", FrontmatterRaw: "status: draft\n", ContentMD: "new\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	revs, _, err := svc.ListRevisions(ctx, actor, p.ID, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 2 {
		t.Fatalf("revisions = %d, want 2", len(revs))
	}

	restored, err := svc.RestoreRevision(ctx, actor, p.ID, revs[1].ID, p.Version)
	if err != nil {
		t.Fatal(err)
	}
	if restored.ContentMD != "old\n" {
		t.Fatalf("restored content = %q, want %q", restored.ContentMD, "old\n")
	}
	if restored.Title != "Renamed" {
		t.Fatalf("restored title = %q, want the current title", restored.Title)
	}
	if restored.FrontmatterRaw != "status: draft\n" {
		t.Fatalf("restored front-matter = %q, want the current one", restored.FrontmatterRaw)
	}
	if restored.Version <= p.Version {
		t.Fatalf("restore should bump the version: %d -> %d", p.Version, restored.Version)
	}
	after, _, err := svc.ListRevisions(ctx, actor, p.ID, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	// Restore never coalesces (specs/database.md §5.1), so the state it
	// replaced stays in the history.
	if len(after) != 3 || after[0].ID == revs[0].ID || after[1].ID != revs[0].ID {
		t.Fatalf("after restore: %d revisions, newest %+v; want a new row above the replaced state", len(after), after[0])
	}
	replaced, err := svc.GetRevision(ctx, actor, p.ID, after[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if replaced.ContentMD != "new\n" {
		t.Fatalf("replaced revision content = %q, want %q", replaced.ContentMD, "new\n")
	}
	full, err := svc.GetRevision(ctx, actor, p.ID, after[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if full.ContentMD != "old\n" {
		t.Fatalf("restore's revision content = %q, want %q", full.ContentMD, "old\n")
	}
}

// A trashed page's revision cannot be restored: restore the page first
// (Q-014 decision 6). Callers who cannot edit still learn nothing.
func TestRestoreRevisionOfTrashedPage(t *testing.T) {
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Doc"})
	if err != nil {
		t.Fatal(err)
	}
	p = savePage(t, svc, actor, p.ID, p.Version, "body\n")
	rev := revisionList(t, pool, ctx, p.ID)[0]
	deletePage(t, svc, actor, p.ID)

	_, err = svc.RestoreRevision(ctx, actor, p.ID, pgutil.FromUUID(rev.ID), p.Version)
	if !errors.Is(err, page.ErrPageTrashed) {
		t.Fatalf("restore on trashed page: %v, want ErrPageTrashed", err)
	}
	outsider := secondUser(t, pool, "bo")
	_, err = svc.RestoreRevision(ctx, outsider, p.ID, pgutil.FromUUID(rev.ID), p.Version)
	if !errors.Is(err, page.ErrNotFound) {
		t.Fatalf("outsider restore on trashed page: %v, want ErrNotFound", err)
	}
}
