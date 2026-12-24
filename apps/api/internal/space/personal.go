package space

// Personal spaces (specs/api.md §2.8): every account created by setup or
// signup gets a PRIVATE space owned by that user, in the same transaction.
// The helpers run inside the caller's transaction; existing accounts are
// not backfilled.

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// PersonalName is the name of a user's personal space: "<displayName>'s
// space", cut to the 100-character column limit.
func PersonalName(displayName string) string {
	const max = 100
	name := []rune(displayName + "'s space")
	if len(name) > max {
		name = name[:max]
	}
	return string(name)
}

// CreatePersonalInTx creates the personal space for a user (with the user
// as OWNER) in the caller's transaction. The slug is derived from the name
// and de-duplicated with "-2", "-3", … like any other derived slug.
func CreatePersonalInTx(ctx context.Context, q *db.Queries, owner uuid.UUID, displayName string) error {
	name := PersonalName(displayName)
	base := DeriveSlug(name)
	for n := 1; n <= 100; n++ {
		slug := base
		if n > 1 {
			slug = fmt.Sprintf("%s-%d", base, n)
		}
		taken, err := q.SlugLiveExists(ctx, db.SlugLiveExistsParams{Slug: slug, ExcludeID: nullUUID})
		if err != nil {
			return fmt.Errorf("check slug: %w", err)
		}
		if taken {
			continue
		}
		row, err := q.CreateSpace(ctx, db.CreateSpaceParams{
			Slug:          slug,
			Name:          name,
			VisibilityKey: ref.SpaceVisibilityPrivate,
			CreatedBy:     pgutil.UUID(owner),
			UpdatedBy:     pgutil.UUID(owner),
		})
		if err != nil {
			return fmt.Errorf("create personal space: %w", err)
		}
		if err := q.CreateSpaceMember(ctx, db.CreateSpaceMemberParams{
			SpaceID: row.ID,
			UserID:  pgutil.UUID(owner),
			RoleKey: ref.SpaceRoleOwner,
		}); err != nil {
			return fmt.Errorf("create personal space member: %w", err)
		}
		return nil
	}
	return fmt.Errorf("derive slug for %q: no free variant", name)
}
