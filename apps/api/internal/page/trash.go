package page

// Trash (M3-T06a, specs/api.md §2.7): list deleted pages, restore a subtree,
// and enqueue an immediate purge. The purge worker itself is out of scope
// here; the row the scheduler-style enqueuer writes is all this produces.

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// TrashItem is one top-level deleted page in the trash listing.
type TrashItem struct {
	ID        uuid.UUID
	Title     string
	Icon      *string
	SpaceID   uuid.UUID
	SpaceName string
	DeletedAt time.Time
}

const (
	defaultTrashPageSize = 50
	trashPagesMax        = 200
)

// ListTrash returns deleted top-level pages in spaces where the actor is
// owner or editor (admins see everything), newest deletion first,
// cursor-paged (specs/api.md §2.7).
func (s *Service) ListTrash(ctx context.Context, actor auth.User, spaceID *uuid.UUID, limit int, cursor string) ([]TrashItem, string, error) {
	q := db.New(s.pool)
	if limit <= 0 || limit > trashPagesMax {
		limit = defaultTrashPageSize
	}
	var cursorDeletedAt pgtype.Timestamptz
	var cursorID pgtype.UUID
	if cursor != "" {
		at, id, err := decodeTrashCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		cursorDeletedAt = pgutil.TimestamptzPtr(&at)
		cursorID = pgutil.UUID(id)
	}
	var spaceArg pgtype.UUID
	if spaceID != nil {
		spaceArg = pgutil.UUID(*spaceID)
	}
	rows, err := q.ListTrashPages(ctx, db.ListTrashPagesParams{
		UserID:          pgutil.UUID(actor.ID),
		IsAdmin:         actor.Role == ref.UserRoleAdmin,
		SpaceID:         spaceArg,
		CursorDeletedAt: cursorDeletedAt,
		CursorID:        cursorID,
		LimitRows:       int32(limit + 1),
	})
	if err != nil {
		return nil, "", fmt.Errorf("list trash: %w", err)
	}
	items := make([]TrashItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, TrashItem{
			ID:        pgutil.FromUUID(r.ID),
			Title:     r.Title,
			Icon:      pgutil.TextPtr(r.Icon),
			SpaceID:   pgutil.FromUUID(r.SpaceID),
			SpaceName: r.SpaceName,
			DeletedAt: r.DeletedAt.Time,
		})
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := rows[limit-1]
		next = encodeTrashCursor(last.DeletedAt.Time, pgutil.FromUUID(last.ID))
	}
	return items, next, nil
}

// RestoreFromTrash revives a deleted page and its subtree (one version bump
// per row, specs/database.md §11 rule 4). A live page is ErrNotFound. When
// the old parent is gone (still deleted or purged), the page attaches to the
// space root so it shows up in the page tree again.
func (s *Service) RestoreFromTrash(ctx context.Context, actor auth.User, pageID uuid.UUID) (Page, error) {
	q := db.New(s.pool)
	row, err := q.GetDeletedPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Page{}, ErrNotFound
		}
		return Page{}, fmt.Errorf("get deleted page: %w", err)
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	canEdit, err := checker.CanEditSpace(ctx, pgutil.FromUUID(row.SpaceID))
	if err != nil {
		return Page{}, err
	}
	if !canEdit {
		return Page{}, ErrForbidden
	}
	if err := q.ReviveDeletedSubtree(ctx, db.ReviveDeletedSubtreeParams{
		ID:        pgutil.UUID(pageID),
		DeletedAt: row.DeletedAt,
	}); err != nil {
		return Page{}, fmt.Errorf("revive subtree: %w", err)
	}
	if err := q.ReparentToSpaceRoot(ctx, pgutil.UUID(pageID)); err != nil {
		return Page{}, fmt.Errorf("reparent restored page: %w", err)
	}
	// The page is live and editor-visible again: the normal read path
	// assembles the response (breadcrumbs, links, version).
	return s.Get(ctx, actor, pageID)
}

// PurgeNow enqueues an immediate PURGE job for a deleted page's subtree
// (specs/api.md §2.7). Only a space owner or an admin may do it.
func (s *Service) PurgeNow(ctx context.Context, actor auth.User, pageID uuid.UUID) error {
	q := db.New(s.pool)
	row, err := q.GetDeletedPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("get deleted page: %w", err)
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	canOwn, err := checker.CanOwnSpace(ctx, pgutil.FromUUID(row.SpaceID))
	if err != nil {
		return err
	}
	if !canOwn {
		return ErrForbidden
	}
	_, err = job.Enqueue(ctx, s.pool, ref.JobKindPurge, purgePayload{PageID: pageID}, time.Time{})
	if err != nil {
		return fmt.Errorf("enqueue purge: %w", err)
	}
	return nil
}

// purgePayload is the PURGE job payload: the subtree rooted at PageID.
type purgePayload struct {
	PageID uuid.UUID `json:"pageId"`
}

// encodeTrashCursor and decodeTrashCursor: base64url of "deletedAt,id", the
// keyset transport for the trash listing (specs/api.md §1.3).
func encodeTrashCursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "," + id.String()))
}

func decodeTrashCursor(s string) (time.Time, uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode trash cursor %q: %w: %w", s, ErrInvalidCursor, err)
	}
	text, idText, found := strings.Cut(string(b), ",")
	if !found {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode trash cursor %q: %w", s, ErrInvalidCursor)
	}
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode trash cursor %q: %w: %w", s, ErrInvalidCursor, err)
	}
	id, err := uuid.Parse(idText)
	if err != nil {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode trash cursor %q: %w: %w", s, ErrInvalidCursor, err)
	}
	return at, id, nil
}
