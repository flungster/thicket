package page

// Presence heartbeat (M3-T08a, specs/api.md §2.7): the page records the
// caller as active and answers with the other users active in the last
// 45 s. In-memory, single instance, advisory only (Q-014 decision 7).

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/presence"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Heartbeat records a presence heartbeat for the page and returns the other
// users active on it. ErrNotFound when the page does not exist or the
// caller cannot read it ([viewer] per API§2.7).
func (s *Service) Heartbeat(ctx context.Context, actor auth.User, pageID uuid.UUID, editing bool) ([]presence.Editor, error) {
	if s.Presence == nil {
		return nil, nil
	}
	q := db.New(s.pool)
	if _, err := q.GetPage(ctx, pgutil.UUID(pageID)); err != nil {
		return nil, ErrNotFound
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable, err := checker.CanReadPage(ctx, pageID)
	if err != nil {
		return nil, fmt.Errorf("presence read check: %w", err)
	}
	if !readable {
		return nil, ErrNotFound
	}
	// Heartbeat returns everyone; the caller filters themselves out.
	s.Presence.Heartbeat(pageID, actor.ID, actor.DisplayName, editing)
	return s.Presence.Editors(pageID, actor.ID), nil
}
