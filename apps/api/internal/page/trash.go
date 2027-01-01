package page

// Trash (M3-T06a, specs/api.md §2.7): list deleted pages, restore a subtree,
// and enqueue an immediate purge. The purge worker itself is out of scope
// here; the row the scheduler-style enqueuer writes is all this produces.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/fracindex"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/keyset"
	"github.com/flungster/thicket/apps/api/internal/markdown"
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

// ListTrash returns deleted top-level pages in spaces where the actor is
// owner or editor (admins see everything), newest deletion first,
// cursor-paged (specs/api.md §2.7).
func (s *Service) ListTrash(ctx context.Context, actor auth.User, spaceID *uuid.UUID, limit int, cursor string) ([]TrashItem, string, error) {
	q := db.New(s.pool)
	limit = keyset.ClampLimit(limit)
	var cursorDeletedAt pgtype.Timestamptz
	var cursorID pgtype.UUID
	if cursor != "" {
		at, id, err := keyset.Decode(cursor)
		if err != nil {
			return nil, "", fmt.Errorf("trash cursor: %w: %w", ErrInvalidCursor, err)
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
		IsAdmin:         actor.IsAdmin(),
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
	if page, more := keyset.PageWindow(items, limit); more {
		items = page
		last := rows[limit-1]
		next = keyset.Encode(last.DeletedAt.Time, pgutil.FromUUID(last.ID))
	}
	return items, next, nil
}

// RestoreFromTrash revives a deleted page and its subtree (one version bump
// per row, specs/database.md §11 rule 4). A live page is ErrNotFound. When
// the old parent is gone (still deleted or purged), the page attaches to the
// space root so it shows up in the page tree again. Placing and reviving run
// in one transaction: a crash between them must not leave a revived page
// parented to a deleted or purged parent.
func (s *Service) RestoreFromTrash(ctx context.Context, actor auth.User, pageID uuid.UUID) (Page, error) {
	q := db.New(s.pool)
	row, err := q.GetDeletedPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Page{}, ErrNotFound
		}
		return Page{}, fmt.Errorf("get deleted page: %w", err)
	}
	checker := authz.For(q, actor)
	// A space the caller is not in is 404; a space they can see but not
	// edit is 403 (specs/api.md §1.6).
	readable, err := checker.CanReadSpace(ctx, pgutil.FromUUID(row.SpaceID))
	if err != nil {
		return Page{}, err
	}
	if !readable {
		return Page{}, ErrNotFound
	}
	canEdit, err := checker.CanEditSpace(ctx, pgutil.FromUUID(row.SpaceID))
	if err != nil {
		return Page{}, err
	}
	if !canEdit {
		return Page{}, ErrForbidden
	}
	if err := database.InTx(ctx, s.pool, func(_ pgx.Tx, tq *db.Queries) error {
		if err := placeForRestore(ctx, tq, row); err != nil {
			return err
		}
		revived, err := tq.ReviveDeletedSubtree(ctx, db.ReviveDeletedSubtreeParams{
			ID:        pgutil.UUID(pageID),
			DeletedAt: row.DeletedAt,
		})
		if err != nil {
			return fmt.Errorf("revive subtree: %w", err)
		}
		// A tag change skips trashed pages (API§2.6), so the tags these
		// pages name may be gone by now.
		for _, r := range revived {
			var props map[string]any
			if err := json.Unmarshal(r.Properties, &props); err != nil {
				return fmt.Errorf("properties of %s: %w", r.ID, err)
			}
			tags := markdown.Tags(props)
			if len(tags) == 0 {
				continue
			}
			if err := s.reconcilePageTags(ctx, tq, pgutil.FromUUID(r.ID), tags); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return Page{}, err
	}
	// The page is live and editor-visible again: the normal read path
	// assembles the response (breadcrumbs, links, version).
	return s.Get(ctx, actor, pageID)
}

// placeForRestore decides where a deleted page comes back: under its old
// parent if that is still live, else at the space root (api.md §2.7). It
// keeps its position unless a live sibling took it meanwhile, in which case
// it goes right after that sibling.
func placeForRestore(ctx context.Context, q *db.Queries, row db.Page) error {
	parentID := row.ParentID
	if parentID.Valid {
		if _, err := q.GetPage(ctx, parentID); errors.Is(err, pgx.ErrNoRows) {
			parentID = pgtype.UUID{}
		} else if err != nil {
			return fmt.Errorf("get old parent: %w", err)
		}
	}
	position := row.Position
	taken, err := q.SiblingPositionTaken(ctx, db.SiblingPositionTakenParams{
		SpaceID: row.SpaceID, ParentID: parentID, Position: position,
	})
	if err != nil {
		return fmt.Errorf("check position: %w", err)
	}
	if taken {
		next, err := q.NextSiblingPosition(ctx, db.NextSiblingPositionParams{
			SpaceID: row.SpaceID, ParentID: parentID, Position: position,
		})
		if err != nil {
			return fmt.Errorf("next sibling: %w", err)
		}
		if position, err = fracindex.KeyBetween(position, textString(next)); err != nil {
			return fmt.Errorf("restore position: %w", err)
		}
	}
	if err := q.PlaceDeletedPage(ctx, db.PlaceDeletedPageParams{
		ID: row.ID, ParentID: parentID, Position: position,
	}); err != nil {
		return fmt.Errorf("place restored page: %w", err)
	}
	return nil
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
	checker := authz.For(q, actor)
	// Same rule as restore: not in the space is 404, in it but not owner
	// (or admin) is 403 (specs/api.md §1.6).
	readable, err := checker.CanReadSpace(ctx, pgutil.FromUUID(row.SpaceID))
	if err != nil {
		return err
	}
	if !readable {
		return ErrNotFound
	}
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
