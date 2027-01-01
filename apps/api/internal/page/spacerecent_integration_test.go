//go:build integration

package page_test

// Integration tests for the space-recent endpoint and childCount
// (specs/api.md §2.3, §2.4, v1.2; task V1.2-T05), against real Postgres.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/space"
)

// bumpUpdated moves a page's updated_at so the ordering tests are deterministic.
func bumpUpdated(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, at time.Time) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE pages SET updated_at = $2 WHERE id = $1`, id, at); err != nil {
		t.Fatalf("bump updated_at: %v", err)
	}
}

func TestSpaceRecentOrdersByUpdatedAtDesc(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	var ids []uuid.UUID
	for i, title := range []string{"Old", "Mid", "New"} {
		p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: title})
		if err != nil {
			t.Fatal(err)
		}
		bumpUpdated(t, pool, p.ID, base.Add(time.Duration(i)*time.Hour))
		ids = append(ids, p.ID)
	}

	items, err := svc.SpaceRecent(ctx, actor, spaceID, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("len = %d, want 3", len(items))
	}
	// New first, then Mid, then Old — despite creation order being the reverse
	// of the update order for the first insert.
	if items[0].Page.ID != ids[2] || items[1].Page.ID != ids[1] || items[2].Page.ID != ids[0] {
		t.Errorf("order = %v, %v, %v; want newest first", items[0].Page.ID, items[1].Page.ID, items[2].Page.ID)
	}
}

func TestSpaceRecentLimitDefaultAndMax(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, pool, ctx := newFixture(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 14; i++ {
		p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "p"})
		if err != nil {
			t.Fatal(err)
		}
		_ = p
		bumpUpdated(t, pool, p.ID, base.Add(time.Duration(i)*time.Minute))
	}

	// Out-of-range limits fall back to the default of 3 (api.md §2.3).
	for _, limit := range []int{0, -1, 13, 100} {
		items, err := svc.SpaceRecent(ctx, actor, spaceID, limit)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 3 {
			t.Errorf("limit %d: len = %d, want 3", limit, len(items))
		}
	}
	items, err := svc.SpaceRecent(ctx, actor, spaceID, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 12 {
		t.Errorf("limit 12: len = %d, want 12", len(items))
	}
}

func TestSpaceRecentOtherUsersPrivateSpace(t *testing.T) {
	t.Parallel()
	svc, spaceSvc, actor, _, pool, ctx := newFixture(t)
	bob := secondUser(t, pool, "bob")
	bobSpace, err := spaceSvc.Create(ctx, bob, space.CreateInput{Name: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, bob, page.CreateInput{SpaceID: bobSpace.ID, Title: "Secret"}); err != nil {
		t.Fatal(err)
	}

	// Bob's space is PRIVATE: ann does not even learn it exists.
	if _, err := svc.SpaceRecent(ctx, actor, bobSpace.ID, 3); !errors.Is(err, page.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	// Bob sees his own.
	items, err := svc.SpaceRecent(ctx, bob, bobSpace.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Page.Title != "Secret" {
		t.Errorf("items = %+v, want one Secret", items)
	}
}

func TestSpaceRecentSkipsDeletedPages(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)
	live, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Live"})
	if err != nil {
		t.Fatal(err)
	}
	gone, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Gone"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, actor, gone.ID); err != nil {
		t.Fatal(err)
	}
	items, err := svc.SpaceRecent(ctx, actor, spaceID, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Page.ID != live.ID {
		t.Errorf("items = %+v, want only the live page", items)
	}
}

func TestSpaceRecentExcerpt(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)
	create := func(title, body string) uuid.UUID {
		p, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: title})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Update(ctx, actor, p.ID, p.Version, page.UpdateInput{
			Title: title, ContentMD: body,
		}); err != nil {
			t.Fatal(err)
		}
		return p.ID
	}

	cases := []struct {
		name string
		body string
		want string
	}{
		{"empty body", "", ""},
		{"code only", "```\nhidden\n```\n", ""},
		{"collapses whitespace", "one   two\n\nthree", "one two three"},
		{"link shows display text", "See [[Notes|0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e]] ok.", "See Notes ok."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := create("x"+tc.name, tc.body)
			items, err := svc.SpaceRecent(ctx, actor, spaceID, 12)
			if err != nil {
				t.Fatal(err)
			}
			var got string
			for _, item := range items {
				if item.Page.ID == id {
					got = item.Excerpt
				}
			}
			if got != tc.want {
				t.Errorf("excerpt = %q, want %q", got, tc.want)
			}
			if strings.Contains(got, "0193f6c2") {
				t.Errorf("excerpt leaks the link id: %q", got)
			}
		})
	}
}

func TestListChildrenChildCountIgnoresDeleted(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)
	parent, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		child, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, ParentID: &parent.ID, Title: "c"})
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			if err := svc.Delete(ctx, actor, child.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	kids, err := svc.ListChildren(ctx, actor, spaceID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 1 {
		t.Fatalf("len = %d, want 1", len(kids))
	}
	if kids[0].ChildCount == nil || *kids[0].ChildCount != 2 {
		t.Errorf("ChildCount = %v, want 2 (deleted child excluded)", kids[0].ChildCount)
	}
}
