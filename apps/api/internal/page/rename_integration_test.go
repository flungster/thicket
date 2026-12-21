//go:build integration

package page_test

// Rename propagation (M2-T05): renaming a page enqueues RENAME_LINKS, and
// the handler rewrites resolved links' display text in the linking pages
// without touching versions (specs/markdown.md §3.1).

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/markdown"
	"github.com/flungster/thicket/apps/api/internal/page"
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
	w := job.New(pool)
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
				// their updated_at (R2-F20).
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
// (markdown.md §3.1, R2-F07).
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

	w := job.New(pool)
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
