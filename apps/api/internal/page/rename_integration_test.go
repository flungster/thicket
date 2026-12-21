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
	for i := 0; i < 3; i++ {
		p, err := svc.Create(ctx, actor, page.CreateInput{
			SpaceID: spaceID, Title: fmt.Sprintf("L%d", i), ContentMD: want,
		})
		if err != nil {
			t.Fatal(err)
		}
		linkerIDs = append(linkerIDs, p.ID)
		linkerVersion = p.Version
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
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("linker %s not rewritten in time: %q", id, got.ContentMD)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}
