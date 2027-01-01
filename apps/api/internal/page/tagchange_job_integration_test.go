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
	"github.com/flungster/thicket/apps/api/internal/job"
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

// Rename rewrites the list, replaces the old tag with the new one and leaves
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

	wantTags(ctx, t, pool, p.ID, "handbook", "reading")
	wantNoTag(ctx, t, pool, "guides")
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

// R10-F08: trashed pages do not keep a tag alive (API§2.6: "no live page").
// The list hides such a tag, so it must not block a rename to its name.
func TestTagOnTrashedPagesOnlyIsFree(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		free func(context.Context, *testing.T, *page.Service, *pgxpool.Pool)
	}{
		{"after a tag change", func(ctx context.Context, t *testing.T, svc *page.Service, pool *pgxpool.Pool) {
			runTagChange(ctx, t, svc, pool, "guides", "")
			wantNoTag(ctx, t, pool, "guides")
		}},
		{"without one", func(context.Context, *testing.T, *page.Service, *pgxpool.Pool) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc, _, actor, spaceID, pool, ctx := newFixture(t)
			trashed := taggedPage(ctx, t, svc, actor, spaceID, "Trashed", "guides")
			live := taggedPage(ctx, t, svc, actor, spaceID, "Live", "manual")
			if err := svc.Delete(ctx, actor, trashed.ID); err != nil {
				t.Fatal(err)
			}
			tc.free(ctx, t, svc, pool)

			renameTag(ctx, t, svc, actor, "manual", "guides")
			runTagJobs(ctx, t, svc, pool)
			wantTags(ctx, t, pool, live.ID, "guides")
		})
	}
}

// R10-F08: a page trashed before a rename comes back with the text it had
// (API§2.6), so its tags must be the ones its text names, subpages included.
func TestRestoreAfterTagChange(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	parent := taggedPage(ctx, t, svc, actor, spaceID, "Parent", "guides", "reading")
	child, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, ParentID: &parent.ID, Title: "Child", FrontmatterRaw: tagsText("guides"),
	})
	if err != nil {
		t.Fatal(err)
	}
	live := taggedPage(ctx, t, svc, actor, spaceID, "Live", "guides")
	if err := svc.Delete(ctx, actor, parent.ID); err != nil {
		t.Fatal(err)
	}
	runTagChange(ctx, t, svc, pool, "guides", "handbook")
	wantNoTag(ctx, t, pool, "guides")

	if _, err := svc.RestoreFromTrash(ctx, actor, parent.ID); err != nil {
		t.Fatal(err)
	}
	wantTags(ctx, t, pool, parent.ID, "guides", "reading")
	wantTags(ctx, t, pool, child.ID, "guides")
	wantTags(ctx, t, pool, live.ID, "handbook")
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
	// Like the deferral's follow-up it names the deferred page.
	store2 := presence.New()
	defer store2.Stop()
	store2.Heartbeat(p.ID, uuid.New(), "Bob", true)
	payload, _ := json.Marshal(map[string]any{
		"from": "guides", "to": "handbook", "attempt": 6, "pageIds": []uuid.UUID{p.ID},
	})
	if _, err := page.New(pool, store2).TagChangeHandler(ctx, db.New(pool), payload); err != nil {
		t.Fatal(err)
	}
	if fm := frontmatterOf(ctx, t, pool, p.ID); !strings.Contains(fm, "handbook") {
		t.Errorf("forced run did not rewrite: %q", fm)
	}
}

// R10-F01: the editor that deferred the page still holds the old tag, and
// its save must not take the page out of the follow-up's reach.
func TestTagChangeSurvivesSaveWhileDeferred(t *testing.T) {
	t.Parallel()
	_, _, actor, spaceID, pool, ctx := newFixture(t)
	store := presence.New()
	defer store.Stop()
	svc := page.New(pool, store)
	p := taggedPage(ctx, t, svc, actor, spaceID, "Open", "guides")
	taggedPage(ctx, t, svc, actor, spaceID, "Closed", "guides")
	store.Heartbeat(p.ID, uuid.New(), "Bob", true)

	renameTag(ctx, t, svc, actor, "guides", "handbook")
	runTagJobs(ctx, t, svc, pool)
	wantTags(ctx, t, pool, p.ID, "guides")

	if _, err := svc.Update(ctx, actor, p.ID, p.Version, page.UpdateInput{
		Title: "Open", FrontmatterRaw: tagsText("guides", "new"), ContentMD: "edited",
	}); err != nil {
		t.Fatal(err)
	}

	left := page.New(pool, nil) // the editor is gone
	if n := runTagJobs(ctx, t, left, pool); n != 1 {
		t.Fatalf("follow-ups run = %d, want 1", n)
	}
	wantTags(ctx, t, pool, p.ID, "handbook", "new")
	wantNoTag(ctx, t, pool, "guides")
}

// The limit holds through saves: someone who stays and keeps saving the old
// tag is rewritten by the seventh run (API§2.6).
func TestTagChangeForcedAfterSixDeferrals(t *testing.T) {
	t.Parallel()
	_, _, actor, spaceID, pool, ctx := newFixture(t)
	store := presence.New()
	defer store.Stop()
	svc := page.New(pool, store)
	p := taggedPage(ctx, t, svc, actor, spaceID, "Open", "guides")
	store.Heartbeat(p.ID, uuid.New(), "Bob", true)

	renameTag(ctx, t, svc, actor, "guides", "handbook")
	version := p.Version
	for run := 1; run <= 6; run++ {
		if n := runTagJobs(ctx, t, svc, pool); n != 1 {
			t.Fatalf("run %d: %d jobs, want 1", run, n)
		}
		wantTags(ctx, t, pool, p.ID, "guides")
		saved, err := svc.Update(ctx, actor, p.ID, version, page.UpdateInput{
			Title: "Open", FrontmatterRaw: tagsText("guides"), ContentMD: strings.Repeat("x", run),
		})
		if err != nil {
			t.Fatal(err)
		}
		version = saved.Version
	}
	runTagJobs(ctx, t, svc, pool)
	wantTags(ctx, t, pool, p.ID, "handbook")
	if n := runTagJobs(ctx, t, svc, pool); n != 0 {
		t.Errorf("%d jobs after the forced run, want none", n)
	}
}

// R10-F02: a run that dies partway is retried with the same payload, and
// the retry finishes the pages that are left.
func TestTagChangeRetryFinishesTheRest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, to string
		want     []string
	}{
		{"rename", "handbook", []string{"handbook"}},
		{"merge", "manual", []string{"manual"}},
		{"delete", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc, _, actor, spaceID, pool, ctx := newFixture(t)
			first := taggedPage(ctx, t, svc, actor, spaceID, "First", "guides")
			second := taggedPage(ctx, t, svc, actor, spaceID, "Second", "guides")
			taggedPage(ctx, t, svc, actor, spaceID, "Target", "manual")
			if _, err := pool.Exec(ctx, `
				CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$;
				CREATE TRIGGER refuse BEFORE UPDATE ON pages FOR EACH ROW WHEN (NEW.title = 'Second') EXECUTE FUNCTION refuse()`); err != nil {
				t.Fatal(err)
			}
			payload, err := json.Marshal(map[string]string{"from": "guides", "to": tc.to})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.TagChangeHandler(ctx, db.New(pool), payload); err == nil {
				t.Fatal("the first run succeeded although a page refused the write")
			}
			wantTags(ctx, t, pool, first.ID, tc.want...)
			wantTags(ctx, t, pool, second.ID, "guides")
			if _, err := pool.Exec(ctx, `DROP TRIGGER refuse ON pages`); err != nil {
				t.Fatal(err)
			}

			out := runTagChange(ctx, t, svc, pool, "guides", tc.to)
			if !strings.Contains(out, `"rewritten":1`) {
				t.Errorf("retry result = %s, want rewritten 1", out)
			}
			wantTags(ctx, t, pool, second.ID, tc.want...)
			wantNoTag(ctx, t, pool, "guides")
		})
	}
}

// R10-F05: a change made while a follow-up waits is the later decision. The
// deferred page must end where a page without an editor ends.
func TestTagChangeWhileFollowUpWaits(t *testing.T) {
	t.Parallel()
	type change struct{ op, name, to string }
	for _, tc := range []struct {
		name   string
		first  change
		second change
		want   []string // tags of the deferred page, from [guides]
		gone   []string
	}{
		{"rename, then rename again", change{"rename", "guides", "handbook"}, change{"rename", "handbook", "docs"}, []string{"docs"}, []string{"guides", "handbook"}},
		{"merge, then rename the target", change{"merge", "guides", "manual"}, change{"rename", "manual", "docs"}, []string{"docs"}, []string{"guides", "manual"}},
		{"rename, then merge the new name", change{"rename", "guides", "handbook"}, change{"merge", "handbook", "manual"}, []string{"manual"}, []string{"guides", "handbook"}},
		{"rename, then delete the new name", change{"rename", "guides", "handbook"}, change{"delete", "handbook", ""}, nil, []string{"guides", "handbook"}},
		{"rename, then change only the case", change{"rename", "guides", "handbook"}, change{"rename", "handbook", "HandBook"}, []string{"HandBook"}, []string{"guides"}},
		{"rename, then merge back", change{"rename", "guides", "handbook"}, change{"merge", "handbook", "guides"}, []string{"guides"}, []string{"handbook"}},
		{"rename the same tag elsewhere", change{"rename", "guides", "handbook"}, change{"rename", "guides", "docs"}, []string{"docs"}, []string{"guides"}},
		{"merge into a tag being deleted", change{"delete", "guides", ""}, change{"merge", "manual", "guides"}, nil, []string{"manual"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, actor, spaceID, pool, ctx := newFixture(t)
			store := presence.New()
			defer store.Stop()
			svc := page.New(pool, store)
			open := taggedPage(ctx, t, svc, actor, spaceID, "Open", "guides")
			taggedPage(ctx, t, svc, actor, spaceID, "Closed", "guides")
			manual := taggedPage(ctx, t, svc, actor, spaceID, "Manual", "manual")
			store.Heartbeat(open.ID, uuid.New(), "Bob", true)

			for _, c := range []change{tc.first, tc.second} {
				var err error
				switch c.op {
				case "rename":
					_, err = svc.RenameTag(ctx, actor, c.name, c.to)
				case "merge":
					_, err = svc.MergeTag(ctx, actor, c.name, c.to)
				case "delete":
					_, err = svc.DeleteTag(ctx, actor, c.name)
				}
				if err != nil {
					t.Fatalf("%s %s: %v", c.op, c.name, err)
				}
				if c == tc.first {
					runTagJobs(ctx, t, svc, pool)
					wantTags(ctx, t, pool, open.ID, "guides")
				}
			}
			// The follow-up and the second change run with the editor gone.
			runTagJobs(ctx, t, page.New(pool, nil), pool)

			wantTags(ctx, t, pool, open.ID, tc.want...)
			for _, name := range tc.gone {
				wantNoTag(ctx, t, pool, name)
			}
			if tc.second.name == "manual" && tc.second.op == "merge" {
				wantTags(ctx, t, pool, manual.ID, "guides")
			}
		})
	}
}

// A second change can also arrive while the first is still running: the
// pages the first has not reached yet go straight to the new name.
func TestTagChangeWhileRunning(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	done := taggedPage(ctx, t, svc, actor, spaceID, "Done", "guides")
	next := taggedPage(ctx, t, svc, actor, spaceID, "Next", "guides")

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rolled back or already done
	if _, err := tx.Exec(ctx, `SELECT 1 FROM pages WHERE id = $1 FOR UPDATE`, pgutil.UUID(next.ID)); err != nil {
		t.Fatal(err)
	}
	renameTag(ctx, t, svc, actor, "guides", "handbook")
	w := job.NewWorker(pool)
	w.Register(ref.JobKindTagChange, svc.TagChangeHandler)
	w.Start()
	defer w.Stop(ctx) //nolint:errcheck // best-effort cleanup
	waitForBlocked(ctx, t, pool, 1)
	wantTags(ctx, t, pool, done.ID, "handbook")

	renameTag(ctx, t, svc, actor, "handbook", "docs")
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	for range 1000 {
		if len(queuedTagJobs(ctx, t, pool)) == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	wantTags(ctx, t, pool, done.ID, "docs")
	wantTags(ctx, t, pool, next.ID, "docs")
	wantNoTag(ctx, t, pool, "guides")
	wantNoTag(ctx, t, pool, "handbook")
}

// A concurrent save wins (API§2.6): the job waits for it, then changes the
// tag in what was saved and nothing else.
func TestTagChangeKeepsConcurrentSave(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	p := taggedPage(ctx, t, svc, actor, spaceID, "Before", "guides")

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rolled back or already done
	n, err := db.New(tx).UpdatePageContent(ctx, db.UpdatePageContentParams{
		ID: pgutil.UUID(p.ID), Title: "Saved", ContentMd: "saved body",
		FrontmatterRaw: tagsText("guides", "new"), Properties: []byte(`{"tags":["guides","new"]}`),
		UpdatedBy: pgutil.UUID(actor.ID), Version: int32(p.Version),
	})
	if err != nil || n != 1 {
		t.Fatalf("save: %d rows, %v", n, err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := svc.TagChangeHandler(ctx, db.New(pool), []byte(`{"from":"guides","to":"handbook"}`))
		done <- err
	}()
	waitForBlocked(ctx, t, pool, 1)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	wantTags(ctx, t, pool, p.ID, "handbook", "new")
	row := livePage(t, pool, p.ID)
	if row.Title != "Saved" || row.ContentMd != "saved body" || int(row.Version) != p.Version+1 {
		t.Errorf("the save was lost: title %q, body %q, version %d", row.Title, row.ContentMd, row.Version)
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

func renameTag(ctx context.Context, t *testing.T, svc *page.Service, actor auth.User, name, to string) {
	t.Helper()
	if _, err := svc.RenameTag(ctx, actor, name, to); err != nil {
		t.Fatalf("rename %s to %s: %v", name, to, err)
	}
}

// queuedTagJobs lists the unfinished TAG_CHANGE jobs in the order the
// worker claims them (DB§11.5), so a follow-up comes after a new change.
func queuedTagJobs(ctx context.Context, t *testing.T, pool *pgxpool.Pool) []db.Job {
	t.Helper()
	all, err := db.New(pool).ListJobsByKind(ctx, ref.JobKindTagChange)
	if err != nil {
		t.Fatal(err)
	}
	all = slices.DeleteFunc(all, func(j db.Job) bool {
		return j.JobStatusKey != ref.JobStatusQueued && j.JobStatusKey != ref.JobStatusRunning
	})
	slices.SortStableFunc(all, func(a, b db.Job) int { return a.RunAt.Time.Compare(b.RunAt.Time) })
	return all
}

// runTagJobs runs the queued TAG_CHANGE jobs once, as if their time had
// come, and returns how many there were. Jobs they enqueue stay queued.
func runTagJobs(ctx context.Context, t *testing.T, svc *page.Service, pool *pgxpool.Pool) int {
	t.Helper()
	queued := queuedTagJobs(ctx, t, pool)
	for _, j := range queued {
		if _, err := svc.TagChangeHandler(ctx, db.New(pool), j.Payload); err != nil {
			t.Fatalf("tag change job %s: %v", j.Payload, err)
		}
		if _, err := pool.Exec(ctx, `UPDATE jobs SET job_status_key = 'SUCCEEDED' WHERE id = $1`, j.ID); err != nil {
			t.Fatal(err)
		}
	}
	return len(queued)
}

// wantNoTag checks that no live tag has the name.
func wantNoTag(ctx context.Context, t *testing.T, pool *pgxpool.Pool, name string) {
	t.Helper()
	if _, err := db.New(pool).FindLiveTagByName(ctx, name); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("tag %q is still live (err %v)", name, err)
	}
}
