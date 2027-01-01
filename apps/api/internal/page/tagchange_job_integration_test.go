//go:build integration

package page_test

// The TAG_CHANGE job (V1.2-T13b, API§2.6 "Tag changes"): rename, merge and
// delete rewrite the pages' front-matter and reconcile page_tags; the
// version guard, trashed pages and presence deferral follow the
// rename-propagation rules.

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/frontmatter"
	"github.com/flungster/thicket/apps/api/internal/markdown"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/presence"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// runTagChange executes the handler with a from/to payload and returns its
// result JSON. An empty to is a delete.
func runTagChange(ctx context.Context, t *testing.T, svc *page.Service, pool *pgxpool.Pool, from, to string) string {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"from": from, "to": to})
	if err != nil {
		t.Fatal(err)
	}
	out, err := svc.TagChangeHandler(ctx, db.New(pool), payload)
	if err != nil {
		t.Fatalf("tag change job: %v", err)
	}
	return string(out)
}

// frontmatterOf reads the page's stored front-matter, trashed pages
// included.
func frontmatterOf(ctx context.Context, t *testing.T, pool *pgxpool.Pool, id uuid.UUID) string {
	t.Helper()
	var fm string
	err := pool.QueryRow(ctx, `SELECT frontmatter_raw FROM pages WHERE id = $1`, pgutil.UUID(id)).Scan(&fm)
	if err != nil {
		t.Fatalf("read front-matter: %v", err)
	}
	return fm
}

// Rename rewrites the list, moves the tag row to the new name and leaves
// every other front-matter line and the page version alone.
func TestTagChangeRename(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	q := db.New(pool)

	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Tagged",
		FrontmatterRaw: "owner: me\ntags:\n  - guides\n  - reading\n",
		ContentMD:      "body",
	})
	if err != nil {
		t.Fatal(err)
	}
	tagID, rowID := tagAndRowByName(ctx, t, pool, p.ID, "guides")

	out := runTagChange(ctx, t, svc, pool, "guides", "handbook")
	if !strings.Contains(out, `"rewritten":1`) {
		t.Fatalf("result = %s, want rewritten 1", out)
	}

	after, err := q.GetPage(ctx, pgutil.UUID(p.ID))
	if err != nil {
		t.Fatal(err)
	}
	fm := after.FrontmatterRaw
	if !strings.Contains(fm, "handbook") || strings.Contains(fm, "guides") {
		t.Errorf("front-matter after rename: %q", fm)
	}
	if !strings.Contains(fm, "reading") || !strings.Contains(fm, "owner: me") {
		t.Errorf("untouched lines lost: %q", fm)
	}
	if int(after.Version) != p.Version {
		t.Errorf("version bumped: %d -> %d", p.Version, after.Version)
	}

	// The tag row moved to the new name in place: the page keeps its
	// page_tags row and the old name is gone.
	live := livePageTags(t, ctx, pool, p.ID)
	if len(live) != 2 {
		t.Fatalf("live page_tags = %+v, want 2", live)
	}
	var renamed bool
	for _, r := range live {
		if r.tagID == tagID {
			renamed = true
			if r.id != rowID {
				t.Errorf("page_tags row replaced: %s -> %s", rowID, r.id)
			}
		}
	}
	if !renamed {
		t.Errorf("tag row %s lost from page_tags: %+v", tagID, live)
	}
	if _, err := q.FindLiveTagByName(ctx, "guides"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("old name still live: %v", err)
	}
	if _, err := q.FindLiveTagByName(ctx, "handbook"); err != nil {
		t.Errorf("new name not live: %v", err)
	}
}

// A case-only rename rewrites the spelling and the row's name; the row and
// the page_tags links are the same ones.
func TestTagChangeCaseOnlyRename(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	q := db.New(pool)

	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Tagged",
		FrontmatterRaw: "tags: Guides\n",
		ContentMD:      "body",
	})
	if err != nil {
		t.Fatal(err)
	}
	tagID, _ := tagAndRowByName(ctx, t, pool, p.ID, "guides")

	out := runTagChange(ctx, t, svc, pool, "Guides", "guides")
	if !strings.Contains(out, `"rewritten":1`) {
		t.Fatalf("result = %s, want rewritten 1", out)
	}

	after, err := q.GetPage(ctx, pgutil.UUID(p.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(after.FrontmatterRaw, "guides") || strings.Contains(after.FrontmatterRaw, "Guides") {
		t.Errorf("front-matter after case-only rename: %q", after.FrontmatterRaw)
	}
	row, err := q.FindLiveTagByName(ctx, "guides")
	if err != nil {
		t.Fatal(err)
	}
	if pgutil.FromUUID(row.ID) != tagID {
		t.Errorf("tag row replaced: %s -> %s", tagID, row.ID)
	}
}

// A bare-string tags value stays a string when one tag remains.
func TestTagChangeRenameSingleString(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Tagged",
		FrontmatterRaw: "tags: guides\n",
		ContentMD:      "body",
	})
	if err != nil {
		t.Fatal(err)
	}

	runTagChange(ctx, t, svc, pool, "guides", "handbook")
	fm := frontmatterOf(ctx, t, pool, p.ID)
	if !strings.Contains(fm, "tags: handbook") || strings.Contains(fm, "- handbook") {
		t.Errorf("single string did not stay a string: %q", fm)
	}
}

// R10-F03: the rewrite touches only the changed tag. Names the tag rule
// rejects, non-strings, other duplicates, quoting and comments all survive;
// no revision is written, so anything lost here would be gone for good.
func TestTagChangeKeepsOtherEntries(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, fm, from, to, want string
	}{
		{"rename", "tags: [guides, home lab, 2026]\n", "guides", "handbook", "tags: [handbook, home lab, 2026]\n"},
		{"delete", "tags: [obsolete, home lab]\n", "obsolete", "", "tags: [home lab]\n"},
		{
			"block list with comments and odd scalars",
			"owner: me\ntags:\n  - guides\n  - 1.10 # the release\n  - null\n  - 'a,b'\n  - Reading\n  - reading\nx: 1\n",
			"guides", "handbook",
			"owner: me\ntags:\n  - handbook\n  - 1.10 # the release\n  - null\n  - 'a,b'\n  - Reading\n  - reading\nx: 1\n",
		},
		{
			// Unindented lists take Patch's text path.
			"unindented list", "tags:\n- guides\n- home lab\n- 1.10\n# who\nowner: me\n", "guides", "",
			"tags:\n  - home lab\n  - 1.10\n# who\nowner: me\n",
		},
		{"merge collapses the target only", "tags: [a b, guides, a b, Manual]\n", "guides", "manual", "tags: [a b, manual, a b]\n"},
		{"name that reads as a number", "tags: [guides, 2026]\n", "guides", "2026", "tags: [\"2026\", 2026]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc, _, actor, spaceID, pool, ctx := newFixture(t)
			p, err := svc.Create(ctx, actor, page.CreateInput{
				SpaceID: spaceID, Title: "Tagged", FrontmatterRaw: tc.fm,
			})
			if err != nil {
				t.Fatal(err)
			}
			runTagChange(ctx, t, svc, pool, tc.from, tc.to)
			if got := frontmatterOf(ctx, t, pool, p.ID); got != tc.want {
				t.Errorf("front-matter:\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// Merge re-points the pages at the target tag (one row even when the page
// carried both) and drops the source row.
func TestTagChangeMerge(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	q := db.New(pool)

	only, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Only guides",
		FrontmatterRaw: "tags:\n  - guides\n",
		ContentMD:      "body",
	})
	if err != nil {
		t.Fatal(err)
	}
	both, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Both",
		FrontmatterRaw: "tags:\n  - guides\n  - manual\n",
		ContentMD:      "body",
	})
	if err != nil {
		t.Fatal(err)
	}
	manualID := tagRowOf(ctx, t, pool, "manual")

	out := runTagChange(ctx, t, svc, pool, "guides", "manual")
	if !strings.Contains(out, `"rewritten":2`) {
		t.Fatalf("result = %s, want rewritten 2", out)
	}

	for _, tc := range []struct {
		name string
		id   uuid.UUID
		want int
	}{
		{"only", only.ID, 1},
		{"both", both.ID, 1},
	} {
		fm := frontmatterOf(ctx, t, pool, tc.id)
		if strings.Contains(fm, "guides") || strings.Count(fm, "manual") != tc.want {
			t.Errorf("%s front-matter after merge: %q", tc.name, fm)
		}
		live := livePageTags(t, ctx, pool, tc.id)
		if len(live) != 1 || live[0].tagID != manualID {
			t.Errorf("%s live page_tags = %+v, want only the manual row", tc.name, live)
		}
	}

	if _, err := q.FindLiveTagByName(ctx, "guides"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("source tag still live: %v", err)
	}
	if _, err := q.FindLiveTagByName(ctx, "manual"); err != nil {
		t.Errorf("target tag not live: %v", err)
	}
}

// R10-F07: the front-matter and page_tags change together. When the
// page_tags write fails the text must not have moved on without it, or the
// retry sees nothing to do and the page stays on the source tag.
func TestTagChangeWritesPageAndTagsTogether(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	p := taggedPage(ctx, t, svc, actor, spaceID, "Tagged", "guides")
	taggedPage(ctx, t, svc, actor, spaceID, "Target", "manual")

	if _, err := pool.Exec(ctx, `
		CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$;
		CREATE TRIGGER refuse BEFORE INSERT OR UPDATE ON page_tags FOR EACH ROW EXECUTE FUNCTION refuse()`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TagChangeHandler(ctx, db.New(pool), []byte(`{"from":"guides","to":"manual"}`)); err == nil {
		t.Fatal("the job succeeded although page_tags refused the write")
	}
	if fm := frontmatterOf(ctx, t, pool, p.ID); !strings.Contains(fm, "guides") {
		t.Errorf("front-matter moved on without page_tags: %q", fm)
	}

	if _, err := pool.Exec(ctx, `DROP TRIGGER refuse ON page_tags`); err != nil {
		t.Fatal(err)
	}
	runTagChange(ctx, t, svc, pool, "guides", "manual")
	wantTags(ctx, t, pool, p.ID, "manual")
}

// R10-F06: the worker pool runs two jobs at a time. Both changes to a page
// must survive when the two rewrite it at once; the rewrite bumps no
// version, so the version guard alone does not see the other job.
func TestTagChangesAtOnceBothApply(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	p := taggedPage(ctx, t, svc, actor, spaceID, "Tagged", "guides", "reading")

	// Holding the row makes both jobs meet at this page.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rolled back or already done
	if _, err := tx.Exec(ctx, `SELECT 1 FROM pages WHERE id = $1 FOR UPDATE`, pgutil.UUID(p.ID)); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	for _, payload := range []string{`{"from":"guides","to":"handbook"}`, `{"from":"reading","to":"books"}`} {
		go func() {
			_, err := svc.TagChangeHandler(ctx, db.New(pool), []byte(payload))
			errs <- err
		}()
	}
	waitForBlocked(ctx, t, pool, 2)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	wantTags(ctx, t, pool, p.ID, "handbook", "books")
}

// The rewrite is not an edit: updated_at, the version and the history stay
// as they were (API§2.6).
func TestTagChangeIsNotAnEdit(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	p := taggedPage(ctx, t, svc, actor, spaceID, "Tagged", "guides")
	before := livePage(t, pool, p.ID)
	revisions := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM page_revisions WHERE page_id = $1`,
			pgutil.UUID(p.ID)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	revisionsBefore := revisions()

	runTagChange(ctx, t, svc, pool, "guides", "handbook")

	after := livePage(t, pool, p.ID)
	if after.FrontmatterRaw == before.FrontmatterRaw {
		t.Fatal("the page was not rewritten")
	}
	if !after.UpdatedAt.Time.Equal(before.UpdatedAt.Time) || after.Version != before.Version {
		t.Errorf("updated_at %v -> %v, version %d -> %d, want both unchanged",
			before.UpdatedAt.Time, after.UpdatedAt.Time, before.Version, after.Version)
	}
	if n := revisions(); n != revisionsBefore {
		t.Errorf("revisions %d -> %d, want unchanged", revisionsBefore, n)
	}
}

// Delete of the page's only tag removes the tags key and soft-deletes the
// tag row; other front-matter stays.
func TestTagChangeDelete(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	q := db.New(pool)

	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Tagged",
		FrontmatterRaw: "owner: me\ntags: guides\n",
		ContentMD:      "body",
	})
	if err != nil {
		t.Fatal(err)
	}

	out := runTagChange(ctx, t, svc, pool, "guides", "")
	if !strings.Contains(out, `"rewritten":1`) {
		t.Fatalf("result = %s, want rewritten 1", out)
	}

	fm := frontmatterOf(ctx, t, pool, p.ID)
	if strings.Contains(fm, "tags") || !strings.Contains(fm, "owner: me") {
		t.Errorf("front-matter after delete: %q", fm)
	}
	if live := livePageTags(t, ctx, pool, p.ID); len(live) != 0 {
		t.Errorf("live page_tags after delete: %+v", live)
	}
	if _, err := q.FindLiveTagByName(ctx, "guides"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("tag still live after delete: %v", err)
	}
}

// A trashed page keeps its front-matter; the job rewrites only live pages.
func TestTagChangeLeavesTrashedPages(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Doomed",
		FrontmatterRaw: "tags:\n  - guides\n",
		ContentMD:      "body",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, actor, p.ID); err != nil {
		t.Fatal(err)
	}

	out := runTagChange(ctx, t, svc, pool, "guides", "")
	if !strings.Contains(out, `"rewritten":0`) {
		t.Fatalf("result = %s, want rewritten 0", out)
	}
	if fm := frontmatterOf(ctx, t, pool, p.ID); !strings.Contains(fm, "guides") {
		t.Errorf("trashed page front-matter changed: %q", fm)
	}
}

// Presence deferral (the rename job's rule, M3-T08): a tagged page with an
// active editor is skipped, a follow-up defers 10 min out, and the seventh
// run rewrites even with an editor present.
func TestTagChangeDefersForActivePresence(t *testing.T) {
	t.Parallel()
	_, _, actor, spaceID, pool, ctx := newFixture(t)
	store := presence.New()
	defer store.Stop()
	svc := page.New(pool, store)

	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Tagged",
		FrontmatterRaw: "tags:\n  - guides\n",
		ContentMD:      "body",
	})
	if err != nil {
		t.Fatal(err)
	}
	store.Heartbeat(p.ID, uuid.New(), "Bob", true)

	out := runTagChange(ctx, t, svc, pool, "guides", "handbook")
	if !strings.Contains(out, `"deferred":1`) || !strings.Contains(out, `"rewritten":0`) {
		t.Fatalf("result = %s, want deferred 1 rewritten 0", out)
	}
	if fm := frontmatterOf(ctx, t, pool, p.ID); strings.Contains(fm, "handbook") {
		t.Errorf("front-matter rewritten despite active presence: %q", fm)
	}

	// The deferral queued a follow-up with attempt 1, 10 min out.
	queued, err := db.New(pool).ListJobsByKind(ctx, ref.JobKindTagChange)
	if err != nil {
		t.Fatal(err)
	}
	var attempts int
	var delaySeconds float64
	for _, j := range queued {
		var followUp struct {
			Attempt int `json:"attempt"`
		}
		if err := json.Unmarshal(j.Payload, &followUp); err != nil {
			t.Fatal(err)
		}
		if followUp.Attempt > 0 {
			attempts, delaySeconds = followUp.Attempt, time.Until(j.RunAt.Time).Seconds()
		}
	}
	if attempts != 1 || delaySeconds < 540 || delaySeconds > 660 {
		t.Fatalf("follow-up attempt=%d delay=%.0fs, want attempt 1, ~600s", attempts, delaySeconds)
	}

	// The seventh run (attempt >= 6) rewrites even with an editor present.
	// Like the deferral's follow-up it carries the row id: the deferred
	// run already moved the row to its new name.
	store2 := presence.New()
	defer store2.Stop()
	store2.Heartbeat(p.ID, uuid.New(), "Bob", true)
	row, err := db.New(pool).FindLiveTagByName(ctx, "handbook")
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{
		"from": "guides", "to": "handbook", "attempt": 6,
		"tagId": pgutil.FromUUID(row.ID).String(),
	})
	if _, err := page.New(pool, store2).TagChangeHandler(ctx, db.New(pool), payload); err != nil {
		t.Fatal(err)
	}
	if fm := frontmatterOf(ctx, t, pool, p.ID); !strings.Contains(fm, "handbook") {
		t.Errorf("forced run did not rewrite: %q", fm)
	}
}

// The version guard of UpdatePageFrontmatter: a stale version writes no
// rows (a concurrent save wins) and leaves the front-matter alone.
func TestUpdatePageFrontmatterVersionGuard(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	q := db.New(pool)

	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Guarded",
		FrontmatterRaw: "tags: guides\n",
		ContentMD:      "body",
	})
	if err != nil {
		t.Fatal(err)
	}

	n, err := q.UpdatePageFrontmatter(ctx, db.UpdatePageFrontmatterParams{
		ID: pgutil.UUID(p.ID), FrontmatterRaw: "tags: handbook\n",
		Properties: []byte(`{"tags":["handbook"]}`), Version: int32(p.Version) + 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("stale version wrote %d rows, want 0", n)
	}
	if fm := frontmatterOf(ctx, t, pool, p.ID); strings.Contains(fm, "handbook") {
		t.Errorf("front-matter changed despite the stale version: %q", fm)
	}

	n, err = q.UpdatePageFrontmatter(ctx, db.UpdatePageFrontmatterParams{
		ID: pgutil.UUID(p.ID), FrontmatterRaw: "tags: handbook\n",
		Properties: []byte(`{"tags":["handbook"]}`), Version: int32(p.Version),
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("current version wrote %d rows, want 1", n)
	}
}

// tagAndRowByName returns the page's live page_tags row for the given tag
// name (citext): the tag's row id and the link row's id.
func tagAndRowByName(ctx context.Context, t *testing.T, pool *pgxpool.Pool, pageID uuid.UUID, name string) (uuid.UUID, uuid.UUID) {
	t.Helper()
	var tagID, rowID uuid.UUID
	err := pool.QueryRow(ctx, `
		SELECT pt.tag_id, pt.id
		FROM page_tags pt JOIN tags t ON t.id = pt.tag_id
		WHERE pt.page_id = $1 AND pt.deleted_at IS NULL AND t.name = $2`,
		pgutil.UUID(pageID), name).Scan(&tagID, &rowID)
	if err != nil {
		t.Fatalf("tag %q link row: %v", name, err)
	}
	return tagID, rowID
}

// tagRowOf looks a live tag up by name and returns its row id.
func tagRowOf(ctx context.Context, t *testing.T, pool *pgxpool.Pool, name string) uuid.UUID {
	t.Helper()
	row, err := db.New(pool).FindLiveTagByName(ctx, name)
	if err != nil {
		t.Fatalf("find tag %q: %v", name, err)
	}
	return pgutil.FromUUID(row.ID)
}

// taggedPage creates a page whose tags list holds the given names.
func taggedPage(ctx context.Context, t *testing.T, svc *page.Service, actor auth.User, spaceID uuid.UUID, title string, tags ...string) page.Page {
	t.Helper()
	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: title, FrontmatterRaw: tagsText(tags...), ContentMD: "body",
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func tagsText(tags ...string) string {
	return "tags: [" + strings.Join(tags, ", ") + "]\n"
}

// wantTags checks that the page carries exactly these tags in all three
// places: front-matter, properties and its live page_tags on live tags.
func wantTags(ctx context.Context, t *testing.T, pool *pgxpool.Pool, id uuid.UUID, want ...string) {
	t.Helper()
	row, err := db.New(pool).GetPage(ctx, pgutil.UUID(id))
	if err != nil {
		t.Fatalf("page %s is not live: %v", id, err)
	}
	props, err := frontmatter.Parse(row.FrontmatterRaw)
	if err != nil {
		t.Fatal(err)
	}
	if got := markdown.Tags(props); !slices.Equal(got, want) {
		t.Errorf("front-matter tags = %v, want %v", got, want)
	}
	var stored map[string]any
	if err := json.Unmarshal(row.Properties, &stored); err != nil {
		t.Fatal(err)
	}
	if got := markdown.Tags(stored); !slices.Equal(got, want) {
		t.Errorf("properties tags = %v, want %v", got, want)
	}
	rows, err := pool.Query(ctx, `
		SELECT t.name::text FROM page_tags pt JOIN tags t ON t.id = pt.tag_id
		WHERE pt.page_id = $1 AND pt.deleted_at IS NULL AND t.deleted_at IS NULL`, pgutil.UUID(id))
	if err != nil {
		t.Fatal(err)
	}
	linked, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(linked)
	want = slices.Sorted(slices.Values(want))
	if !slices.Equal(linked, want) {
		t.Errorf("page_tags = %v, want %v", linked, want)
	}
}

// waitForBlocked waits until n statements of this database wait for a lock.
func waitForBlocked(ctx context.Context, t *testing.T, pool *pgxpool.Pool, n int) {
	t.Helper()
	for range 500 {
		var blocked int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d blocked statements", n)
}
