//go:build integration

package page_test

// Page revisions (M3-T04, specs/database.md §5.1): the coalescing rule for
// one author's burst, a new revision after the window or by another author,
// the front-matter-only update from a properties PATCH, and a restore being
// a normal save.

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// revisionList returns the live revisions of a page, newest first.
func revisionList(t *testing.T, pool *pgxpool.Pool, ctx context.Context, pageID uuid.UUID) []db.PageRevision {
	t.Helper()
	rows, err := pool.Query(ctx, `
		SELECT id, created_at, updated_at, deleted_at, page_id, page_version,
		       title, frontmatter_raw, content_md, author_id
		FROM page_revisions
		WHERE page_id = $1 AND deleted_at IS NULL
		ORDER BY created_at DESC`, pageIDToBytes(pageID))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []db.PageRevision
	for rows.Next() {
		var r db.PageRevision
		if err := rows.Scan(
			&r.ID, &r.CreatedAt, &r.UpdatedAt, &r.DeletedAt, &r.PageID,
			&r.PageVersion, &r.Title, &r.FrontmatterRaw, &r.ContentMd, &r.AuthorID,
		); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// pageIDToBytes converts a google UUID to the pgx UUID's byte array.
func pageIDToBytes(id uuid.UUID) [16]byte {
	var out [16]byte
	copy(out[:], id[:])
	return out
}

// backdateRevisions ages every revision of a page past the coalescing window.
func backdateRevisions(t *testing.T, pool *pgxpool.Pool, pageID uuid.UUID) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `
		UPDATE page_revisions SET created_at = now() - interval '11 minutes'
		WHERE page_id = $1`, pageIDToBytes(pageID)); err != nil {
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
	if revisions[0].Title != "Doc" || revisions[0].AuthorID.Bytes != uuidToBytes(actor.ID) {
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

func uuidToBytes(id uuid.UUID) [16]byte {
	var out [16]byte
	copy(out[:], id[:])
	return out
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
