//go:build integration

package page_test

// Rename propagation (M2-T05): renaming a page enqueues RENAME_LINKS, and
// the handler rewrites resolved links' display text in the linking pages
// without touching versions (specs/markdown.md §3.1).

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/markdown"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/presence"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

func TestRenamePropagatesLinkText(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	alpha, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("See [[Alpha|%s]] and [[Alpha]].", alpha.ID)
	var linkerIDs []uuid.UUID
	var linkerVersion int
	updated := map[uuid.UUID]time.Time{}
	for i := 0; i < 3; i++ {
		p, err := svc.Create(ctx, actor, page.CreateInput{
			SpaceID: spaceID, Title: fmt.Sprintf("L%d", i), ContentMD: want,
		})
		if err != nil {
			t.Fatal(err)
		}
		linkerIDs = append(linkerIDs, p.ID)
		linkerVersion = p.Version
		updated[p.ID] = p.UpdatedAt
	}

	// Rename through the service: enqueues the job in the same transaction.
	if _, err := svc.Update(ctx, actor, alpha.ID, alpha.Version, page.UpdateInput{
		Title: "Beta", ContentMD: "target body",
	}); err != nil {
		t.Fatal(err)
	}

	// Run the queue for real: one worker with the page handler.
	w := job.NewWorker(pool)
	w.Register(ref.JobKindRenameLinks, svc.RenameLinksHandler)
	w.Start()
	defer func() { _ = w.Stop(context.Background()) }()

	newWant := fmt.Sprintf("See [[Beta|%s]] and [[Alpha]].", alpha.ID)
	deadline := time.Now().Add(15 * time.Second)
	for _, id := range linkerIDs {
		for {
			got, err := svc.Get(ctx, actor, id)
			if err != nil {
				t.Fatal(err)
			}
			if got.ContentMD == newWant {
				if got.Version != linkerVersion {
					t.Errorf("linker %s version bumped: %d -> %d", id, linkerVersion, got.Version)
				}
				// Propagation is not a user edit: the linking pages keep
				// their updated_at.
				if !got.UpdatedAt.Equal(updated[id]) {
					t.Errorf("linker %s updated_at bumped: %v -> %v", id, updated[id], got.UpdatedAt)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("linker %s not rewritten in time: %q", id, got.ContentMD)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// Titles may contain [ ] | inside a wiki link; the display text substitutes
// the lookalikes ［ ］ ｜ so the rewritten link stays well-formed
// (markdown.md §3.1).
func TestRenameSubstitutesLookalikes(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	gamma, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Gamma"})
	if err != nil {
		t.Fatal(err)
	}
	linker, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Linker",
		ContentMD: fmt.Sprintf("See [[Gamma|%s]].", gamma.ID),
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Update(ctx, actor, gamma.ID, gamma.Version, page.UpdateInput{
		Title: "A|B]", ContentMD: "body",
	}); err != nil {
		t.Fatal(err)
	}

	w := job.NewWorker(pool)
	w.Register(ref.JobKindRenameLinks, svc.RenameLinksHandler)
	w.Start()
	defer func() { _ = w.Stop(context.Background()) }()

	want := fmt.Sprintf("See [[A｜B］|%s]].", gamma.ID)
	deadline := time.Now().Add(15 * time.Second)
	for {
		got, err := svc.Get(ctx, actor, linker.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.ContentMD == want {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not rewritten in time: %q want %q", got.ContentMD, want)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// The rewritten body still parses as one resolved link.
	links := markdown.Extract(want, nil).Links
	if len(links) != 1 || links[0].TargetID == nil || *links[0].TargetID != gamma.ID {
		t.Fatalf("rewritten body does not parse: %+v", links)
	}
}

// The trigger's opt-out GUC is transaction-local, so an ordinary update
// must still bump updated_at: both after rename propagation has run on a
// page and on one that never went through it.
func TestOrdinaryUpdateBumpsUpdatedAt(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	alpha, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	linker, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Linker", ContentMD: fmt.Sprintf("See [[Alpha|%s]].", alpha.ID),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Rename propagation rewrites the linking page without bumping it.
	if _, err := svc.Update(ctx, actor, alpha.ID, alpha.Version, page.UpdateInput{
		Title: "Beta", ContentMD: "target body",
	}); err != nil {
		t.Fatal(err)
	}
	w := job.NewWorker(pool)
	w.Register(ref.JobKindRenameLinks, svc.RenameLinksHandler)
	w.Start()
	defer func() { _ = w.Stop(context.Background()) }()

	waitRewritten := func(id uuid.UUID, want string) page.Page {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for {
			got, err := svc.Get(ctx, actor, id)
			if err != nil {
				t.Fatal(err)
			}
			if got.ContentMD == want {
				return got
			}
			if time.Now().After(deadline) {
				t.Fatalf("page %s not rewritten in time: %q", id, got.ContentMD)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	// After propagation, an ordinary edit on the linking page bumps it.
	propagated := waitRewritten(linker.ID, fmt.Sprintf("See [[Beta|%s]].", alpha.ID))
	edited, err := svc.Update(ctx, actor, linker.ID, propagated.Version, page.UpdateInput{
		ContentMD: "user edit after propagation",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !edited.UpdatedAt.After(propagated.UpdatedAt) {
		t.Errorf("updated_at after ordinary update: %v -> %v",
			propagated.UpdatedAt, edited.UpdatedAt)
	}

	// A page that never went through propagation also bumps.
	fresh, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Fresh"})
	if err != nil {
		t.Fatal(err)
	}
	renovated, err := svc.Update(ctx, actor, fresh.ID, fresh.Version, page.UpdateInput{
		ContentMD: "first edit",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !renovated.UpdatedAt.After(fresh.UpdatedAt) {
		t.Errorf("updated_at after ordinary update: %v -> %v", fresh.UpdatedAt, renovated.UpdatedAt)
	}
}

// Presence deferral (M3-T08a, plan M2-T05 skip rule): a rename whose
// linking page has an active editor rewrites nothing, defers a follow-up
// job 10 min out, and forces the rewrite once the deferrals run out.
func TestRenameDefersForActivePresence(t *testing.T) {
	t.Parallel()
	_, _, actor, spaceID, pool, ctx := newFixture(t)
	store := presence.New()
	defer store.Stop()
	svc := page.New(pool, store)

	alpha, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	linker, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Linker",
		ContentMD: fmt.Sprintf("See [[Alpha|%s]].", alpha.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, actor, alpha.ID, alpha.Version, page.UpdateInput{
		Title: "Beta", ContentMD: "target body",
	}); err != nil {
		t.Fatal(err)
	}

	// An editor is on the linking page: the rename defers.
	store.Heartbeat(linker.ID, uuid.New(), "Bob", true)
	payload, _ := json.Marshal(map[string]any{
		"pageId": alpha.ID, "oldTitle": "Alpha", "newTitle": "Beta",
	})
	out, err := svc.RenameLinksHandler(ctx, db.New(pool), payload)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"deferred":1`) || !strings.Contains(string(out), `"rewritten":0`) {
		t.Fatalf("result = %s, want deferred 1 rewritten 0", out)
	}
	after, err := db.New(pool).GetPage(ctx, pgutil.UUID(linker.ID))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(after.ContentMd, "[[Beta|") {
		t.Fatal("link text rewritten despite active presence")
	}

	// The deferral queued a follow-up with attempt 1, 10 min out.
	queued, err := db.New(pool).ListJobsByKind(ctx, ref.JobKindRenameLinks)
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
	forced, _ := json.Marshal(map[string]any{
		"pageId": alpha.ID, "oldTitle": "Alpha", "newTitle": "Beta", "attempt": 6,
	})
	forcedStore := presence.New()
	defer forcedStore.Stop()
	forcedStore.Heartbeat(linker.ID, uuid.New(), "Bob", true)
	if _, err := page.New(pool, forcedStore).RenameLinksHandler(ctx, db.New(pool), forced); err != nil {
		t.Fatal(err)
	}
	after, err = db.New(pool).GetPage(ctx, pgutil.UUID(linker.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(after.ContentMd, fmt.Sprintf("[[Beta|%s]]", alpha.ID)) {
		t.Fatal("forced rename did not rewrite the link text")
	}
}

// A deferred job can run after a later rename: it must write the page's
// current title, not the one in its payload (markdown.md §3.1).
func TestRenameStaleJobKeepsCurrentTitle(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	alpha, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	linker, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Linker",
		ContentMD: fmt.Sprintf("See [[Alpha|%s]].", alpha.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	version := alpha.Version
	for _, title := range []string{"Beta", "Gamma"} {
		p, err := svc.Update(ctx, actor, alpha.ID, version, page.UpdateInput{Title: title})
		if err != nil {
			t.Fatal(err)
		}
		version = p.Version
	}

	stale, _ := json.Marshal(map[string]any{
		"pageId": alpha.ID, "oldTitle": "Alpha", "newTitle": "Beta", "attempt": 1,
	})
	if _, err := svc.RenameLinksHandler(ctx, db.New(pool), stale); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(ctx, actor, linker.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("See [[Gamma|%s]].", alpha.ID); got.ContentMD != want {
		t.Fatalf("content = %q, want %q", got.ContentMD, want)
	}
}

// A save landing between the handler's read and write must survive: the
// rewrite applies to the version it read, else starts over.
func TestRenameDoesNotOverwriteConcurrentSave(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	target, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "New"})
	if err != nil {
		t.Fatal(err)
	}
	link := fmt.Sprintf("[[Old|%s]]", target.ID)
	linker, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "L", ContentMD: link})
	if err != nil {
		t.Fatal(err)
	}

	// The user's save holds the row lock while the handler runs.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := db.New(tx).UpdatePageContent(ctx, db.UpdatePageContentParams{
		ID: pgutil.UUID(linker.ID), Title: "L", Properties: []byte("{}"),
		ContentMd: link + " and my new text", UpdatedBy: pgutil.UUID(actor.ID),
		Version: int32(linker.Version),
	}); err != nil {
		t.Fatal(err)
	}

	payload, err := json.Marshal(map[string]any{"pageId": target.ID, "oldTitle": "Old", "newTitle": "New"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := svc.RenameLinksHandler(ctx, db.New(pool), payload)
		done <- err
	}()
	// Long enough for the handler to read the row and block on the write.
	time.Sleep(500 * time.Millisecond)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	got, err := svc.Get(ctx, actor, linker.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("[[New|%s]] and my new text", target.ID); got.ContentMD != want {
		t.Errorf("content = %q, want %q", got.ContentMD, want)
	}
}

// Linking-page gate (M4, specs/markdown.md §3.1): a linking page is
// rewritten only if the user who last updated it is still active and can
// read the renamed page. A removed member's or a disabled user's page keeps
// the old title.
func TestRenameSkipsLinkersWhoLostAccess(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	q := db.New(pool)

	// Two members of the space: bob and carol.
	member := func(username string) (uuid.UUID, auth.User) {
		t.Helper()
		row, err := q.CreateUser(ctx, db.CreateUserParams{
			Email: username + "@example.com", Username: username,
			DisplayName: username, RoleKey: "MEMBER",
		})
		if err != nil {
			t.Fatal(err)
		}
		u := auth.User{ID: uuid.UUID(row.ID.Bytes), Username: username, Role: ref.UserRoleMember}
		if err := q.UpsertSpaceMember(ctx, db.UpsertSpaceMemberParams{
			SpaceID: pgutil.UUID(spaceID), UserID: pgutil.UUID(u.ID),
			RoleKey: ref.SpaceRoleEditor,
		}); err != nil {
			t.Fatal(err)
		}
		return uuid.UUID(row.ID.Bytes), u
	}
	bobID, bob := member("bob")
	carolID, carol := member("carol")

	target, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	link := fmt.Sprintf("See [[Alpha|%s]].", target.ID)
	bobPage, err := svc.Create(ctx, bob, page.CreateInput{
		SpaceID: spaceID, Title: "Bob's note", ContentMD: link,
	})
	if err != nil {
		t.Fatal(err)
	}
	carolPage, err := svc.Create(ctx, carol, page.CreateInput{
		SpaceID: spaceID, Title: "Carol's note", ContentMD: link,
	})
	if err != nil {
		t.Fatal(err)
	}

	// bob is removed from the space; carol is disabled. The link rows now
	// belong to users who cannot read the renamed page.
	if err := q.SoftDeleteSpaceMember(ctx, db.SoftDeleteSpaceMemberParams{
		SpaceID: pgutil.UUID(spaceID), UserID: pgutil.UUID(bobID),
	}); err != nil {
		t.Fatal(err)
	}
	if err := q.UpdateUserDisabledAt(ctx, db.UpdateUserDisabledAtParams{
		ID:         pgutil.UUID(carolID),
		DisabledAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}

	// Rename as the (still-active) owner.
	if _, err := svc.Update(ctx, actor, target.ID, target.Version, page.UpdateInput{
		Title: "Beta", ContentMD: "target body",
	}); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{
		"pageId": target.ID, "oldTitle": "Alpha", "newTitle": "Beta",
	})
	if _, err := svc.RenameLinksHandler(ctx, db.New(pool), payload); err != nil {
		t.Fatal(err)
	}

	for _, p := range []page.Page{bobPage, carolPage} {
		got, err := svc.Get(ctx, actor, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.ContentMD != link {
			t.Errorf("%s's linking page was rewritten despite lost access: %q",
				p.ID, got.ContentMD)
		}
	}

	// An active member who can still read the page is rewritten: prove the
	// rewrite still happens for readable linkers by restoring bob's
	// membership and running the handler again.
	if err := q.UpsertSpaceMember(ctx, db.UpsertSpaceMemberParams{
		SpaceID: pgutil.UUID(spaceID), UserID: pgutil.UUID(bobID),
		RoleKey: ref.SpaceRoleEditor,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RenameLinksHandler(ctx, db.New(pool), payload); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(ctx, actor, bobPage.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("See [[Beta|%s]].", target.ID); got.ContentMD != want {
		t.Errorf("restored member's page not rewritten: %q, want %q", got.ContentMD, want)
	}
}

// Link syntax shown as code is text, not a link, and stays as written.
func TestRenameLeavesCodeAlone(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	target, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "New"})
	if err != nil {
		t.Fatal(err)
	}
	old := fmt.Sprintf("[[Old|%s]]", target.ID)
	body := "See " + old + " and `" + old + "`.\n\n```\n" + old + "\n```\n\n    " + old + "\n\n!" + old + "\n"
	linker, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "L", ContentMD: body})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{"pageId": target.ID, "oldTitle": "Old", "newTitle": "New"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RenameLinksHandler(ctx, db.New(pool), payload); err != nil {
		t.Fatal(err)
	}

	got, err := svc.Get(ctx, actor, linker.ID)
	if err != nil {
		t.Fatal(err)
	}
	renamed := fmt.Sprintf("[[New|%s]]", target.ID)
	want := "See " + renamed + " and `" + old + "`.\n\n```\n" + old + "\n```\n\n    " + old + "\n\n!" + renamed + "\n"
	if got.ContentMD != want {
		t.Errorf("content = %q, want %q", got.ContentMD, want)
	}
}

// In a table the separator is written "\|". The backslash is not part of the
// title, and a rename must keep it.
func TestLinkInTableKeepsEscapedPipe(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)

	target, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "New"})
	if err != nil {
		t.Fatal(err)
	}
	table := func(title string) string {
		return fmt.Sprintf("| a |\n| - |\n| [[%s\\|%s]] |\n", title, target.ID)
	}
	linker, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "L", ContentMD: table("Old")})
	if err != nil {
		t.Fatal(err)
	}
	if len(linker.Links) != 1 || linker.Links[0].Title != "Old" {
		t.Fatalf("links = %+v, want the title Old", linker.Links)
	}
	payload, err := json.Marshal(map[string]any{"pageId": target.ID, "oldTitle": "Old", "newTitle": "New"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RenameLinksHandler(ctx, db.New(pool), payload); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(ctx, actor, linker.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ContentMD != table("New") {
		t.Errorf("content = %q, want %q", got.ContentMD, table("New"))
	}
}
