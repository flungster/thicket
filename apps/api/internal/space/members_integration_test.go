//go:build integration

package space_test

// Concurrent owner changes must not leave a space without an owner: the
// last-owner guard takes one per-space advisory lock before reading roles,
// so a second demotion or removal waits and then sees the updated count.

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"
)

// countOwners returns the live owner memberships of a space.
func countOwners(t *testing.T, ctx context.Context, q *db.Queries, spaceID uuid.UUID) int64 {
	t.Helper()

	n, err := q.CountActiveSpaceOwners(ctx, pgutil.UUID(spaceID))
	if err != nil {
		t.Fatalf("count owners: %v", err)
	}

	return n
}

// TestConcurrentOwnerRemoval checks that two concurrent removals of the only
// two owners leave exactly one owner: whichever call reaches the per-space
// advisory lock second must fail instead of removing the last owner.
func TestConcurrentOwnerRemoval(t *testing.T) {
	t.Parallel()

	svc, q, _, ctx := newService(t)

	ann := newUser(t, ctx, q, "ann", "MEMBER")
	bob := newUser(t, ctx, q, "bob", "MEMBER")

	homelab, err := svc.Create(ctx, ann, space.CreateInput{Name: "Homelab"})
	if err != nil {
		t.Fatal(err)
	}

	// Both users are owners, so either can remove the other.
	if err := addMember(ctx, q, homelab.ID, bob.ID, ref.SpaceRoleOwner); err != nil {
		t.Fatal(err)
	}

	results := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)

	remove := func(actor auth.User, target uuid.UUID) {
		defer wg.Done()
		results <- svc.RemoveMember(ctx, actor, homelab.ID, target)
	}

	go remove(ann, bob.ID)
	go remove(bob, ann.ID)
	wg.Wait()

	// Without the lock both calls count two owners and succeed; with it one
	// waits, then counts one owner and fails with ErrLastOwner. If the
	// second call starts so late that its role read already sees one owner,
	// it must still fail (with ErrNotFound: the target was removed).
	first, second := <-results, <-results

	loser := first
	if loser == nil {
		loser = second
	}

	if !errors.Is(loser, space.ErrLastOwner) && !errors.Is(loser, space.ErrNotFound) {
		t.Errorf("losing removal = %v, want ErrLastOwner or ErrNotFound", loser)
	}

	if n := countOwners(t, ctx, q, homelab.ID); n != 1 {
		t.Errorf("owners left = %d, want 1", n)
	}
}

// TestSetMemberRoleRestoresRemovedMembership is R5-F23: removing a member and
// setting their role again must restore the soft-deleted row in place
// (standards §1.1), not leave a dead row plus a fresh live one.
func TestSetMemberRoleRestoresRemovedMembership(t *testing.T) {
	t.Parallel()

	svc, q, _, ctx := newService(t)

	ann := newUser(t, ctx, q, "erin", "MEMBER")
	bob := newUser(t, ctx, q, "frank", "MEMBER")

	homelab, err := svc.Create(ctx, ann, space.CreateInput{Name: "Homelab"})
	if err != nil {
		t.Fatal(err)
	}

	if err := addMember(ctx, q, homelab.ID, bob.ID, ref.SpaceRoleEditor); err != nil {
		t.Fatal(err)
	}

	if err := svc.RemoveMember(ctx, ann, homelab.ID, bob.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.SetMemberRole(ctx, ann, homelab.ID, bob.ID, ref.SpaceRoleOwner); err != nil {
		t.Fatal(err)
	}

	n, err := q.CountSpaceMemberRows(ctx, db.CountSpaceMemberRowsParams{
		SpaceID: pgutil.UUID(homelab.ID),
		UserID:  pgutil.UUID(bob.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("membership rows = %d, want exactly one (restored in place)", n)
	}

	role, err := q.GetLiveSpaceMemberRole(ctx, db.GetLiveSpaceMemberRoleParams{
		SpaceID: pgutil.UUID(homelab.ID),
		UserID:  pgutil.UUID(bob.ID),
	})
	if err != nil {
		t.Fatalf("restored membership is not live: %v", err)
	}
	if role != ref.SpaceRoleOwner {
		t.Errorf("restored role = %s, want OWNER", role)
	}
}

// TestConcurrentOwnerDemotion is the demotion counterpart of
// TestConcurrentOwnerRemoval: two concurrent SetMemberRole calls that each
// demote one of the only two owners must not both succeed.
func TestConcurrentOwnerDemotion(t *testing.T) {
	t.Parallel()

	svc, q, _, ctx := newService(t)

	ann := newUser(t, ctx, q, "carol", "MEMBER")
	bob := newUser(t, ctx, q, "dave", "MEMBER")

	homelab, err := svc.Create(ctx, ann, space.CreateInput{Name: "Homelab"})
	if err != nil {
		t.Fatal(err)
	}

	if err := addMember(ctx, q, homelab.ID, bob.ID, ref.SpaceRoleOwner); err != nil {
		t.Fatal(err)
	}

	results := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)

	demote := func(actor auth.User, target uuid.UUID) {
		defer wg.Done()

		_, err := svc.SetMemberRole(ctx, actor, homelab.ID, target, ref.SpaceRoleEditor)
		results <- err
	}

	go demote(ann, bob.ID)
	go demote(bob, ann.ID)
	wg.Wait()

	first, second := <-results, <-results

	loser := first
	if loser == nil {
		loser = second
	}

	if !errors.Is(loser, space.ErrLastOwner) && !errors.Is(loser, space.ErrForbidden) {
		t.Errorf("losing demotion = %v, want ErrLastOwner or ErrForbidden", loser)
	}

	if n := countOwners(t, ctx, q, homelab.ID); n != 1 {
		t.Errorf("owners left = %d, want 1", n)
	}
}
