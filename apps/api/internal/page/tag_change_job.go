package page

// The TAG_CHANGE job (V1.2-T13b, API§2.6 "Tag changes"): rewrite the
// front-matter of every live page carrying the tag and reconcile its
// page_tags rows. Rename and case-only rename move the tag row itself
// (page_tags points at the row id, so the links stay), merge re-points the
// pages at the target tag and drops the source row, delete strips the tag.
// The presence skip and deferral timing follow rename propagation (M2-T05,
// M3-T08); rewrites bump no version and write no revision, and a
// concurrent save wins (the version-checked write applies no rows).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/frontmatter"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/markdown"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Deferral timing: the same 10 min / max 6 shape as the rename job.
const (
	tagChangePresenceDelay = 10 * time.Minute
	tagChangePresenceMax   = 6
)

// TagChangeHandler is the job handler for TAG_CHANGE. Its signature matches
// job.Handler so the wiring registers it directly; every write is its own
// autocommit statement (the worker's), because UpdatePageFrontmatter's
// updated_at opt-out is transaction-local.
func (s *Service) TagChangeHandler(ctx context.Context, q *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
	var p tagChangePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("decode tag change payload: %w", err)
	}
	// A follow-up carries the row id, which survives the rename; the first
	// run resolves the name. A tag that died in between leaves nothing to
	// do. Page text always matches the payload's From spelling, which the
	// row's rename does not touch.
	var tagID pgtype.UUID
	if p.TagId != "" {
		id, err := uuid.Parse(p.TagId)
		if err != nil {
			return nil, fmt.Errorf("tag change payload tagId: %w", err)
		}
		if _, err := q.TagById(ctx, pgutil.UUID(id)); errors.Is(err, pgx.ErrNoRows) {
			return json.RawMessage(`{"rewritten":0,"deferred":0,"skipped":0}`), nil
		} else if err != nil {
			return nil, fmt.Errorf("find tag %s: %w", p.TagId, err)
		}
		tagID = pgutil.UUID(id)
	} else {
		row, err := q.FindLiveTagByName(ctx, p.From)
		if errors.Is(err, pgx.ErrNoRows) {
			return json.RawMessage(`{"rewritten":0,"deferred":0,"skipped":0}`), nil
		}
		if err != nil {
			return nil, fmt.Errorf("find tag %q: %w", p.From, err)
		}
		tagID = row.ID
	}

	// A merge targets another live row; a rename (or a case-only rename)
	// has no other live tag under the new name and moves the row itself.
	// The row must adopt its new name before the page rewrites, so
	// reconcile finds the same row by the new spelling.
	target, targetErr := db.FindLiveTagByNameRow{}, error(nil)
	targetFound := false
	if p.To != "" {
		target, targetErr = q.FindLiveTagByName(ctx, p.To)
		switch {
		case targetErr == nil:
			targetFound = true
		case !errors.Is(targetErr, pgx.ErrNoRows):
			return nil, fmt.Errorf("find tag %q: %w", p.To, targetErr)
		}
	}
	merging := targetFound && target.ID != tagID
	if !merging && p.To != "" {
		if err := q.RenameTagRow(ctx, db.RenameTagRowParams{ID: tagID, Name: p.To}); err != nil {
			return nil, fmt.Errorf("rename tag row: %w", err)
		}
	}

	ids, err := q.TagChangePages(ctx, tagID)
	if err != nil {
		return nil, fmt.Errorf("list tagged pages: %w", err)
	}
	force := p.Attempt >= tagChangePresenceMax
	var rewritten, deferred, skipped int
	for _, id := range ids {
		for {
			row, err := q.GetPage(ctx, id)
			if errors.Is(err, pgx.ErrNoRows) {
				break // trashed since it was listed
			}
			if err != nil {
				return nil, fmt.Errorf("get tagged page: %w", err)
			}
			parsed, err := frontmatter.Parse(row.FrontmatterRaw)
			if err != nil {
				skipped++ // unparseable front-matter stays untouched
				break
			}
			names := markdown.Tags(parsed)
			newNames, changed := applyTagChange(names, p.From, p.To)
			if !changed {
				break
			}
			// M3-T08: skip pages with an active editor; the follow-up job
			// retries after they leave.
			if !force && s.presence != nil && s.presence.Active(pgutil.FromUUID(id)) {
				deferred++
				break
			}
			patched, err := patchTagsFrontmatter(row.FrontmatterRaw, parsed, newNames)
			if err != nil {
				return nil, fmt.Errorf("patch front-matter of %s: %w", id, err)
			}
			_, propsJSON, err := marshalProperties(patched)
			if err != nil {
				return nil, fmt.Errorf("properties of %s: %w", id, err)
			}
			n, err := q.UpdatePageFrontmatter(ctx, db.UpdatePageFrontmatterParams{
				ID:             id,
				FrontmatterRaw: patched,
				Properties:     propsJSON,
				Version:        row.Version,
			})
			if err != nil {
				return nil, fmt.Errorf("rewrite tagged page: %w", err)
			}
			if n > 0 {
				if err := s.reconcilePageTags(ctx, q, pgutil.FromUUID(id), newNames); err != nil {
					return nil, err
				}
				rewritten++
				break
			}
			// Saved in between: rewrite the new front-matter instead.
		}
	}

	// The source row goes once no live page carries it (API§2.6); a rename
	// keeps its (renamed) row.
	if p.To == "" || merging {
		if err := q.SoftDeleteTagIfUnused(ctx, tagID); err != nil {
			return nil, fmt.Errorf("delete tag row: %w", err)
		}
	}

	if deferred > 0 {
		next := tagChangePayload{
			From: p.From, To: p.To, Attempt: p.Attempt + 1,
			TagId: pgutil.FromUUID(tagID).String(),
		}
		if _, err := job.Enqueue(ctx, s.pool, ref.JobKindTagChange, next,
			time.Now().UTC().Add(tagChangePresenceDelay)); err != nil {
			return nil, fmt.Errorf("enqueue tag change retry: %w", err)
		}
	}
	return json.RawMessage(fmt.Sprintf(`{"rewritten":%d,"deferred":%d,"skipped":%d}`,
		rewritten, deferred, skipped)), nil
}

// applyTagChange computes the page's tag list after the change: matching
// names take the new spelling (or drop out when to is empty, a delete) and
// the result stays deduplicated case-insensitively, first spelling wins.
func applyTagChange(names []string, from, to string) ([]string, bool) {
	changed := false
	out := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, name := range names {
		if strings.EqualFold(name, from) {
			changed = true
			if to == "" {
				continue
			}
			name = to
		}
		lower := strings.ToLower(name)
		if seen[lower] {
			continue
		}
		seen[lower] = true
		out = append(out, name)
	}
	return out, changed
}

// patchTagsFrontmatter writes the new tag list back into the front-matter
// text, keeping every other line (frontmatter.Patch). A page that stored a
// bare string keeps one when a single tag remains; an empty list removes
// the tags key.
func patchTagsFrontmatter(fm string, parsed map[string]any, newNames []string) (string, error) {
	if len(newNames) == 0 {
		return frontmatter.Patch(fm, nil, []string{"tags"})
	}
	// The list encodes as []any; valueToNode only knows JSON-safe values.
	items := make([]any, len(newNames))
	for i, name := range newNames {
		items[i] = name
	}
	var value any = items
	if _, ok := parsed["tags"].(string); ok && len(newNames) == 1 {
		value = newNames[0]
	}
	return frontmatter.Patch(fm, map[string]any{"tags": value}, nil)
}
