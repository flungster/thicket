package page

// Admin tag changes (API§2.6 "Tag changes"): rename, merge and delete each
// validate their inputs and enqueue a TAG_CHANGE job that rewrites the
// pages carrying the tag (handler in tag_change_job.go, plan V1.2-T13b).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/markdown"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// tagChangePayload is the TAG_CHANGE job payload. From is the tag being
// renamed, merged or deleted; To is the tag it becomes, empty for a delete.
// Attempt counts the presence deferrals like the rename job's (M2-T05), and
// PageIDs are the pages the last run deferred: a follow-up is for them only,
// so it leaves alone what was tagged since.
type tagChangePayload struct {
	From    string      `json:"from"`
	To      string      `json:"to,omitempty"`
	Attempt int         `json:"attempt,omitempty"`
	PageIDs []uuid.UUID `json:"pageIds,omitempty"`
}

const invalidTagNameMessage = "Tag names are 1–64 characters with no spaces, # or ,."

// RenameTag enqueues a TAG_CHANGE job renaming the live tag name to to.
// Unknown tags are ErrNotFound; another live tag already spelled to is a
// 409. tags are citext, so a case-only rename targets the same row and is
// allowed.
func (s *Service) RenameTag(ctx context.Context, actor auth.User, name, to string) (db.Job, error) {
	if !markdown.ValidTagName(to) {
		return db.Job{}, httpx.ValidationError(map[string]string{"to": invalidTagNameMessage})
	}
	from, err := s.liveTag(ctx, name)
	if err != nil {
		return db.Job{}, err
	}
	// A tag only trashed pages carry is hidden from the list; it must not
	// hold on to its name.
	if err := db.New(s.pool).SoftDeleteTagIfUnused(ctx, to); err != nil {
		return db.Job{}, fmt.Errorf("retire tag %q: %w", to, err)
	}
	if err := s.noTagConflict(ctx, from, to, "to"); err != nil {
		return db.Job{}, err
	}
	return s.enqueueTagChange(ctx, actor, tagChangePayload{From: from.Name, To: to})
}

// MergeTag enqueues a TAG_CHANGE job moving every use of name into into.
// Both tags must be live (API§2.6); merging a tag into itself, including
// under another spelling of the same name, is a 400.
func (s *Service) MergeTag(ctx context.Context, actor auth.User, name, into string) (db.Job, error) {
	if !markdown.ValidTagName(into) {
		return db.Job{}, httpx.ValidationError(map[string]string{"into": invalidTagNameMessage})
	}
	if strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(into)) {
		return db.Job{}, httpx.ValidationError(map[string]string{"into": "The tags are the same."})
	}
	from, err := s.liveTag(ctx, name)
	if err != nil {
		return db.Job{}, err
	}
	target, err := s.liveTag(ctx, into)
	if err != nil {
		return db.Job{}, err
	}
	return s.enqueueTagChange(ctx, actor, tagChangePayload{From: from.Name, To: target.Name})
}

// DeleteTag enqueues a TAG_CHANGE job removing the tag from every page;
// the job soft-deletes the tag row once no live page carries it.
func (s *Service) DeleteTag(ctx context.Context, actor auth.User, name string) (db.Job, error) {
	from, err := s.liveTag(ctx, name)
	if err != nil {
		return db.Job{}, err
	}
	return s.enqueueTagChange(ctx, actor, tagChangePayload{From: from.Name})
}

// liveTag looks up a live tag by name; unknown (or soft-deleted) tags map
// to ErrNotFound. names longer than the tags CHECK allows simply never
// match a stored tag.
func (s *Service) liveTag(ctx context.Context, name string) (db.FindLiveTagByNameRow, error) {
	tag, err := db.New(s.pool).FindLiveTagByName(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.FindLiveTagByNameRow{}, httpx.ErrNotFound
	}
	if err != nil {
		return db.FindLiveTagByNameRow{}, fmt.Errorf("find tag %q: %w", name, err)
	}
	return tag, nil
}

// noTagConflict 409s when a live tag other than from already carries the
// name. The lookup is citext, so it matches any spelling of name.
func (s *Service) noTagConflict(ctx context.Context, from db.FindLiveTagByNameRow, name, field string) error {
	target, err := db.New(s.pool).FindLiveTagByName(ctx, name)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("check tag %q: %w", name, err)
	case target.ID != from.ID:
		return httpx.FieldConflict(field, "Another tag is already called "+name+".")
	}
	return nil
}

// enqueueTagChange queues the change and points the unfinished changes it
// outdates at its result. Without that, a follow-up waiting for an editor
// would bring back a tag this change renames away.
func (s *Service) enqueueTagChange(ctx context.Context, actor auth.User, p tagChangePayload) (db.Job, error) {
	var row db.Job
	err := database.InTx(ctx, s.pool, func(tx pgx.Tx, q *db.Queries) error {
		if _, err := q.LockUnfinishedTagChanges(ctx); err != nil {
			return fmt.Errorf("lock unfinished tag changes: %w", err)
		}
		if err := q.RetargetTagChanges(ctx, db.RetargetTagChangesParams{FromName: p.From, ToName: p.To}); err != nil {
			return fmt.Errorf("retarget tag changes: %w", err)
		}
		var err error
		row, err = job.EnqueueAs(ctx, tx, ref.JobKindTagChange, p, time.Time{}, &actor.ID)
		return err
	})
	if err != nil {
		return db.Job{}, fmt.Errorf("enqueue tag change: %w", err)
	}
	return row, nil
}

// RenameTag POST /tags/rename: admin only (API§2.6).
func (h *Handlers) RenameTag(ctx context.Context, request openapi.RenameTagRequestObject) (openapi.RenameTagResponseObject, error) {
	actor, err := auth.Admin(ctx)
	if err != nil {
		return nil, err
	}
	j, err := h.Service.RenameTag(ctx, actor, request.Body.Name, request.Body.To)
	if err != nil {
		return nil, err
	}
	return openapi.RenameTag202JSONResponse{JobId: openapi_types.UUID(j.ID.Bytes)}, nil
}

// MergeTags POST /tags/merge: admin only (API§2.6).
func (h *Handlers) MergeTags(ctx context.Context, request openapi.MergeTagsRequestObject) (openapi.MergeTagsResponseObject, error) {
	actor, err := auth.Admin(ctx)
	if err != nil {
		return nil, err
	}
	j, err := h.Service.MergeTag(ctx, actor, request.Body.Name, request.Body.Into)
	if err != nil {
		return nil, err
	}
	return openapi.MergeTags202JSONResponse{JobId: openapi_types.UUID(j.ID.Bytes)}, nil
}

// DeleteTag POST /tags/delete: admin only (API§2.6).
func (h *Handlers) DeleteTag(ctx context.Context, request openapi.DeleteTagRequestObject) (openapi.DeleteTagResponseObject, error) {
	actor, err := auth.Admin(ctx)
	if err != nil {
		return nil, err
	}
	j, err := h.Service.DeleteTag(ctx, actor, request.Body.Name)
	if err != nil {
		return nil, err
	}
	return openapi.DeleteTag202JSONResponse{JobId: openapi_types.UUID(j.ID.Bytes)}, nil
}
