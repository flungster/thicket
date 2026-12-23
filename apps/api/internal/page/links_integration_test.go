//go:build integration

package page_test

// Link and tag reconciliation on save (M2-T03): add, remove and re-add
// without duplicates, resolution order, and late resolution on page
// creation and rename (specs/database.md §11.6, specs/markdown.md §3.1).

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"
)

// linkRow is one page_links row as the tests see it.
type linkRow struct {
	id       uuid.UUID
	targetID *uuid.UUID
	title    string
	kind     string
	deleted  bool
}

// linksOf reads every page_links row of a page, deleted ones included.
func linksOf(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pageID uuid.UUID) []linkRow {
	t.Helper()
	rows, err := pool.Query(ctx,
		`SELECT id, target_page_id, target_title, link_kind_key, deleted_at IS NOT NULL
		 FROM page_links WHERE source_page_id = $1 ORDER BY created_at`, pageID)
	if err != nil {
		t.Fatalf("query links: %v", err)
	}
	defer rows.Close()
	var out []linkRow
	for rows.Next() {
		var (
			r      linkRow
			target *uuid.UUID
		)
		if err := rows.Scan(&r.id, &target, &r.title, &r.kind, &r.deleted); err != nil {
			t.Fatalf("scan link: %v", err)
		}
		r.targetID = target
		out = append(out, r)
	}
	return out
}

func liveLinks(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pageID uuid.UUID) []linkRow {
	t.Helper()
	var out []linkRow
	for _, r := range linksOf(t, ctx, pool, pageID) {
		if !r.deleted {
			out = append(out, r)
		}
	}
	return out
}

// The add → remove → re-add cycle: one row per natural key, the re-add
// revives the soft-deleted row instead of inserting a duplicate.
func TestLinkReconcileAddRemoveReadd(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	target, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	source, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Source", ContentMD: "See [[Alpha]] twice [[Alpha]].",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Add: one live row, resolved, and the duplicate link collapsed.
	rows := linksOf(t, ctx, pool, source.ID)
	if len(rows) != 1 || rows[0].deleted || rows[0].title != "Alpha" ||
		rows[0].kind != "WIKI" || rows[0].targetID == nil || *rows[0].targetID != target.ID {
		t.Fatalf("after create: %+v", rows)
	}
	firstID := rows[0].id

	// Remove: the row is soft-deleted.
	if _, err := svc.Update(ctx, actor, source.ID, source.Version, page.UpdateInput{
		Title: "Source", ContentMD: "Nothing here.",
	}); err != nil {
		t.Fatal(err)
	}
	if rows := linksOf(t, ctx, pool, source.ID); len(rows) != 1 || !rows[0].deleted {
		t.Fatalf("after remove: %+v", rows)
	}

	// Re-add: the same row is revived, no duplicate.
	if _, err := svc.Update(ctx, actor, source.ID, source.Version+1, page.UpdateInput{
		Title: "Source", ContentMD: "Back to [[Alpha]].",
	}); err != nil {
		t.Fatal(err)
	}
	rows = linksOf(t, ctx, pool, source.ID)
	if len(rows) != 1 || rows[0].deleted || rows[0].id != firstID {
		t.Fatalf("after re-add: %+v (want id %s)", rows, firstID)
	}
}

// Unresolved links keep target_page_id NULL while no page carries the title.
func TestLinkStaysUnresolved(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	source, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "S", ContentMD: "[[Nowhere]]",
	})
	if err != nil {
		t.Fatal(err)
	}
	rows := liveLinks(t, ctx, pool, source.ID)
	if len(rows) != 1 || rows[0].targetID != nil || rows[0].title != "Nowhere" {
		t.Fatalf("links: %+v", rows)
	}
}

// Code spans and code blocks never produce links; embeds record as EMBED.
func TestLinkKindsAndCodeExclusion(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	if _, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Alpha"}); err != nil {
		t.Fatal(err)
	}
	source, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "S",
		ContentMD: "![[Alpha]]\n\n`[[Alpha]]`\n\n```\n[[Alpha]]\n```\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	rows := liveLinks(t, ctx, pool, source.ID)
	if len(rows) != 1 || rows[0].kind != "EMBED" || rows[0].title != "Alpha" {
		t.Fatalf("links: %+v", rows)
	}
}

// Resolution order (specs/markdown.md §3.1): the unique page in the
// linking page's space wins over same-titled pages elsewhere; an ambiguous
// title stays unresolved.
func TestResolutionOrder(t *testing.T) {
	t.Parallel()
	svc, spaceSvc, actor, spaceID, pool, ctx := newFixture(t)

	other, err := spaceSvc.Create(ctx, actor, space.CreateInput{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	doc1, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Doc"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: other.ID, Title: "Doc"}); err != nil {
		t.Fatal(err)
	}

	// Same space wins.
	inHome, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Home", ContentMD: "[[Doc]]"})
	if err != nil {
		t.Fatal(err)
	}
	rows := liveLinks(t, ctx, pool, inHome.ID)
	if len(rows) != 1 || rows[0].targetID == nil || *rows[0].targetID != doc1.ID {
		t.Fatalf("same-space resolution: %+v", rows)
	}

	// No candidate in the linking page's space and several readable
	// candidates: ambiguous, unresolved.
	third, err := spaceSvc.Create(ctx, actor, space.CreateInput{Name: "Third"})
	if err != nil {
		t.Fatal(err)
	}
	lost, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: third.ID, Title: "Lost", ContentMD: "[[Doc]]"})
	if err != nil {
		t.Fatal(err)
	}
	if rows := liveLinks(t, ctx, pool, lost.ID); len(rows) != 1 || rows[0].targetID != nil {
		t.Fatalf("ambiguous resolution: %+v", rows)
	}
}

// Creating the target page resolves the links waiting for it.
func TestLateResolutionOnCreate(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	linker, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Linker", ContentMD: "Waiting for [[Future]].",
	})
	if err != nil {
		t.Fatal(err)
	}
	if rows := liveLinks(t, ctx, pool, linker.ID); len(rows) != 1 || rows[0].targetID != nil {
		t.Fatalf("before: %+v", rows)
	}
	future, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Future"})
	if err != nil {
		t.Fatal(err)
	}
	rows := liveLinks(t, ctx, pool, linker.ID)
	if len(rows) != 1 || rows[0].targetID == nil || *rows[0].targetID != future.ID {
		t.Fatalf("after create: %+v", rows)
	}
	// The stored text is not rewritten (specs/markdown.md §3.1).
	got, err := svc.Get(ctx, actor, linker.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ContentMD != "Waiting for [[Future]]." {
		t.Errorf("content rewritten: %q", got.ContentMD)
	}
}

// Renaming a page resolves the links waiting for the new title.
func TestLateResolutionOnRename(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	linker, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Linker", ContentMD: "[[Placeholder]]",
	})
	if err != nil {
		t.Fatal(err)
	}
	target, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Placeholder"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, actor, target.ID, target.Version, page.UpdateInput{
		Title: "Renamed", ContentMD: "now with a real title",
	}); err != nil {
		t.Fatal(err)
	}
	rows := liveLinks(t, ctx, pool, linker.ID)
	if len(rows) != 1 || rows[0].targetID == nil || *rows[0].targetID != target.ID {
		t.Fatalf("after rename: %+v", rows)
	}
}

// A soft-deleted editor must not drive late resolution: the source page's
// last editor is gone, so the link stays unresolved even though the deleted
// account could still read the target's space.
func TestLateResolutionDeletedEditor(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	waiter, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Waiting", ContentMD: "Waiting for [[Target]].",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`UPDATE users SET deleted_at = now() WHERE id = $1`, actor.ID); err != nil {
		t.Fatalf("soft-delete editor: %v", err)
	}
	if _, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Target",
	}); err != nil {
		t.Fatal(err)
	}
	if rows := liveLinks(t, ctx, pool, waiter.ID); len(rows) != 1 || rows[0].targetID != nil {
		t.Fatalf("a deleted editor drove late resolution: %+v", rows)
	}
}

// Resolution never crosses the read boundary (markdown.md §3.1): a
// title resolves to a page only when the linking page's author can read its
// space — on save and on late resolution alike.
func TestResolutionReadScoped(t *testing.T) {
	t.Parallel()
	svc, spaceSvc, actor, spaceID, pool, ctx := newFixture(t)
	bob := secondUser(t, pool, "bob")
	bobSpace, err := spaceSvc.Create(ctx, bob, space.CreateInput{Name: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, bob, page.CreateInput{
		SpaceID: bobSpace.ID, Title: "Bob only",
	}); err != nil {
		t.Fatal(err)
	}

	// On save: the unique candidate for the title is in Bob's private
	// space, so Ann's link must stay unresolved.
	waiter, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Waiting Ann", ContentMD: "Waiting for [[Bob only]].",
	})
	if err != nil {
		t.Fatal(err)
	}
	rows := liveLinks(t, ctx, pool, waiter.ID)
	if len(rows) != 1 || rows[0].targetID != nil {
		t.Fatalf("save resolved into an unreadable space: %+v", rows)
	}

	// Late resolution: the source page's author is Ann (last editor), and
	// Bob renaming his page into her waiting title must not resolve her
	// link into his private space.
	waiter2, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Waiting again", ContentMD: "Waiting for [[Wallaby]].",
	})
	if err != nil {
		t.Fatal(err)
	}
	wallaby, err := svc.Create(ctx, bob, page.CreateInput{
		SpaceID: bobSpace.ID, Title: "Wallaby placeholder",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, bob, wallaby.ID, wallaby.Version, page.UpdateInput{
		Title: "Wallaby", ContentMD: "private",
	}); err != nil {
		t.Fatal(err)
	}
	rows = liveLinks(t, ctx, pool, waiter2.ID)
	if len(rows) != 1 || rows[0].targetID != nil {
		t.Fatalf("late resolution leaked into an unreadable space: %+v", rows)
	}

	// Positive control: a PUBLIC space is readable by any signed-in user,
	// so the same title does resolve.
	publicSpace, err := spaceSvc.Create(ctx, bob, space.CreateInput{
		Name: "Public", Visibility: ref.SpaceVisibilityPublic,
	})
	if err != nil {
		t.Fatal(err)
	}
	openBook, err := svc.Create(ctx, bob, page.CreateInput{
		SpaceID: publicSpace.ID, Title: "Open book",
	})
	if err != nil {
		t.Fatal(err)
	}
	waiter3, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Waiting public", ContentMD: "See [[Open book]].",
	})
	if err != nil {
		t.Fatal(err)
	}
	rows = liveLinks(t, ctx, pool, waiter3.ID)
	if len(rows) != 1 || rows[0].targetID == nil || *rows[0].targetID != openBook.ID {
		t.Fatalf("public resolution failed: %+v", rows)
	}
}

// Page carries its live outgoing links (api.md §2.4): ordered by
// title, pageId set only when the link is resolved and the caller can read
// the target.
func TestPageLinks(t *testing.T) {
	t.Parallel()
	svc, spaceSvc, actor, spaceID, pool, ctx := newFixture(t)
	bob := secondUser(t, pool, "bob")
	bobSpace, err := spaceSvc.Create(ctx, bob, space.CreateInput{Name: "Bob"})
	if err != nil {
		t.Fatal(err)
	}

	target, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Wallaby facts"})
	if err != nil {
		t.Fatal(err)
	}
	secret, err := svc.Create(ctx, bob, page.CreateInput{SpaceID: bobSpace.ID, Title: "Shared doc"})
	if err != nil {
		t.Fatal(err)
	}

	src, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID,
		Title:   "Sources",
		ContentMD: "See [[Wallaby facts]], [[Shared doc]] and " +
			"[[Never existed]].",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a link resolved before access was lost: point the
	// unresolved "Shared doc" row at Bob's private page.
	if _, err := pool.Exec(ctx,
		`UPDATE page_links SET target_page_id = $2
		 WHERE source_page_id = $1 AND target_title = 'Shared doc' AND target_page_id IS NULL`,
		src.ID, secret.ID); err != nil {
		t.Fatal(err)
	}

	got, err := svc.Get(ctx, actor, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []page.PageLink{
		{Title: "Never existed"},
		{Title: "Shared doc"}, // resolved, but Ann cannot read it
		{Title: "Wallaby facts", PageID: &target.ID},
	}
	if len(got.Links) != len(want) {
		t.Fatalf("links = %+v, want %+v", got.Links, want)
	}
	for i := range want {
		if got.Links[i].Title != want[i].Title {
			t.Fatalf("link %d = %q, want %q (order)", i, got.Links[i].Title, want[i].Title)
		}
		switch {
		case want[i].PageID == nil && got.Links[i].PageID != nil:
			t.Fatalf("link %q leaked pageId %s", want[i].Title, *got.Links[i].PageID)
		case want[i].PageID != nil && (got.Links[i].PageID == nil || *got.Links[i].PageID != *want[i].PageID):
			t.Fatalf("link %q pageId = %v, want %s", want[i].Title, got.Links[i].PageID, *want[i].PageID)
		}
	}
}

type pageTagRow struct {
	id      uuid.UUID
	tagID   uuid.UUID
	deleted bool
}

func pageTagRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pageID uuid.UUID) []pageTagRow {
	t.Helper()
	rows, err := pool.Query(ctx,
		`SELECT id, tag_id, deleted_at IS NOT NULL FROM page_tags WHERE page_id = $1 ORDER BY created_at`, pageID)
	if err != nil {
		t.Fatalf("query page_tags: %v", err)
	}
	defer rows.Close()
	var out []pageTagRow
	for rows.Next() {
		var r pageTagRow
		if err := rows.Scan(&r.id, &r.tagID, &r.deleted); err != nil {
			t.Fatalf("scan page_tag: %v", err)
		}
		out = append(out, r)
	}
	return out
}

// Tag reconciliation: names deduplicate case-insensitively, removal
// soft-deletes the page_tags row, and re-adding revives both the tag and
// its link.
func TestTagReconcile(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Tagged",
		FrontmatterRaw: "tags:\n  - reading\n  - Reading\n",
		ContentMD:      "body",
	})
	if err != nil {
		t.Fatal(err)
	}
	tagID, rowID := tagRow(t, ctx, pool, p.ID)

	// Remove the tag: the reading page_tags row soft-deletes and the
	// writing one is created; the old row is kept for revival.
	p2, err := svc.Update(ctx, actor, p.ID, p.Version, page.UpdateInput{
		Title:          "Tagged",
		FrontmatterRaw: "tags: writing\n",
		ContentMD:      "body",
	})
	if err != nil {
		t.Fatal(err)
	}
	rows := pageTagRows(t, ctx, pool, p.ID)
	if len(rows) != 2 || !rows[0].deleted || rows[0].tagID != tagID || rows[0].id != rowID || rows[1].deleted {
		t.Fatalf("after remove: %+v (want old id %s tag %s)", rows, rowID, tagID)
	}
	if id := tagIDOf(t, ctx, pool, "writing"); id.String() == uuid.Nil.String() {
		t.Fatal("writing tag not created")
	}

	// Re-add: the reading page_tags row revives (same id), writing goes.
	if _, err := svc.Update(ctx, actor, p2.ID, p2.Version, page.UpdateInput{
		Title:          "Tagged",
		FrontmatterRaw: "tags:\n  - reading\n",
		ContentMD:      "body",
	}); err != nil {
		t.Fatal(err)
	}
	live := livePageTags(t, ctx, pool, p.ID)
	if len(live) != 1 || live[0].id != rowID || live[0].tagID != tagID {
		t.Fatalf("after re-add: %+v (want id %s tag %s)", live, rowID, tagID)
	}
}

func livePageTags(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pageID uuid.UUID) []pageTagRow {
	t.Helper()
	var out []pageTagRow
	for _, r := range pageTagRows(t, ctx, pool, pageID) {
		if !r.deleted {
			out = append(out, r)
		}
	}
	return out
}

// Invalid tag names are skipped, not saved: a save whose front-matter holds
// a name that fails the tags.name CHECK must succeed and index only the
// valid names, with the front-matter kept byte-identical.
func TestTagReconcileSkipsInvalidNames(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	// "a\u000Bb" (vertical tab) and "a\u2003b" (em space) used to slip
	// past the Go filter and fail the tags.name CHECK, so the save 500'd;
	// "ok" must still index. The escapes are YAML's, not
	// literal control characters: the parser rejects those outright.
	raw := "tags:\n  - my tag\n  - ok\n  - '#noisy'\n  - \"a\\u000Bb\"\n  - \"a\\u2003b\"\n"
	p, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID:        spaceID,
		Title:          "Half-tagged",
		FrontmatterRaw: raw,
		ContentMD:      "body",
	})
	if err != nil {
		t.Fatalf("save with invalid tag names: %v", err)
	}
	live := livePageTags(t, ctx, pool, p.ID)
	if len(live) != 1 {
		t.Fatalf("live tags: %+v (want only 'ok')", live)
	}
	if id := tagIDOf(t, ctx, pool, "ok"); id != live[0].tagID {
		t.Fatalf("tagged %q, want ok", id)
	}
	for _, bad := range []string{"my tag", "a\u000Bb", "a\u2003b"} {
		if id := tagIDOf(t, ctx, pool, bad); id.String() != uuid.Nil.String() {
			t.Fatalf("invalid tag %q was created", bad)
		}
	}
	// The front-matter stays byte-identical.
	got, err := svc.Get(ctx, actor, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.FrontmatterRaw != raw {
		t.Fatalf("front-matter rewritten:\n%q\nwant\n%q", got.FrontmatterRaw, raw)
	}
}

// tagRow returns the single live tag of a page plus its page_tags row id.
func tagRow(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pageID uuid.UUID) (uuid.UUID, uuid.UUID) {
	t.Helper()
	rows := pageTagRows(t, ctx, pool, pageID)
	if len(rows) != 1 || rows[0].deleted {
		t.Fatalf("page tags: %+v", rows)
	}
	var name string
	if err := pool.QueryRow(ctx, `SELECT name FROM tags WHERE id = $1 AND deleted_at IS NULL`, rows[0].tagID).Scan(&name); err != nil {
		t.Fatalf("tag lookup: %v", err)
	}
	if name != "reading" {
		t.Fatalf("tag name = %q", name)
	}
	return rows[0].tagID, rows[0].id
}

func tagIDOf(t *testing.T, ctx context.Context, pool *pgxpool.Pool, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := pool.QueryRow(ctx,
		`SELECT id FROM tags WHERE name = $1 AND deleted_at IS NULL`, name).Scan(&id)
	if err != nil {
		return uuid.Nil
	}
	return id
}

// Every save enqueues its SEARCH_INDEX outbox job in the same transaction
// (architecture.md §8 rule 4).
func TestSearchIndexOutbox(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Indexed", ContentMD: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if n := searchIndexJobs(t, ctx, pool, p.ID); n != 1 {
		t.Fatalf("after create: %d SEARCH_INDEX jobs, want 1", n)
	}
	if _, err := svc.Update(ctx, actor, p.ID, p.Version, page.UpdateInput{
		Title: "Indexed", ContentMD: "hello again",
	}); err != nil {
		t.Fatal(err)
	}
	if n := searchIndexJobs(t, ctx, pool, p.ID); n != 2 {
		t.Fatalf("after update: %d SEARCH_INDEX jobs, want 2", n)
	}
}

func searchIndexJobs(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pageID uuid.UUID) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM jobs
		 WHERE job_kind_key = 'SEARCH_INDEX' AND payload->>'pageId' = $1 AND deleted_at IS NULL`,
		pageID.String()).Scan(&n); err != nil {
		t.Fatalf("count SEARCH_INDEX jobs: %v", err)
	}
	return n
}

// A uuid naming no page (mistyped, or purged since) is recorded unresolved
// instead of failing the save on the foreign key (database.md §4.2).
func TestLinkToMissingPageStaysUnresolved(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	missing := uuid.NewString()
	body := "[[Gone|" + missing + "]]\n\n```thicket-view\ncollection: " + missing + "\n```\n"
	source, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Source", ContentMD: body})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, actor, source.ID, source.Version, page.UpdateInput{
		Title: "Source", ContentMD: body + "more\n",
	}); err != nil {
		t.Fatal(err)
	}
	rows := liveLinks(t, ctx, pool, source.ID)
	if len(rows) != 1 || rows[0].title != "Gone" || rows[0].targetID != nil {
		t.Fatalf("links = %+v, want one unresolved link to Gone", rows)
	}
}
