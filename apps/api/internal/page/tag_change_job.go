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

	"github.com/flungster/thicket/apps/api/internal/database"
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
// job.Handler so the wiring registers it directly. Each page is rewritten in
// its own transaction.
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
		outcome, err := s.rewriteTaggedPage(ctx, id, p, force)
		if err != nil {
			return nil, err
		}
		switch outcome {
		case tagPageRewritten:
			rewritten++
		case tagPageDeferred:
			deferred++
		case tagPageSkipped:
			skipped++
		case tagPageUnchanged:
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

// tagPageOutcome is what rewriteTaggedPage did with a page.
type tagPageOutcome int

const (
	tagPageUnchanged tagPageOutcome = iota // gone, or nothing to change
	tagPageRewritten
	tagPageDeferred // someone is present
	tagPageSkipped  // unparseable front-matter stays untouched
)

// rewriteTaggedPage applies the change to one page. Front-matter, properties
// and page_tags commit together, so a failure leaves the page for the retry.
func (s *Service) rewriteTaggedPage(ctx context.Context, id pgtype.UUID, p tagChangePayload, force bool) (tagPageOutcome, error) {
	for {
		outcome := tagPageUnchanged
		err := database.InTx(ctx, s.pool, func(_ pgx.Tx, q *db.Queries) error {
			row, err := q.GetPage(ctx, id)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // trashed since it was listed
			}
			if err != nil {
				return fmt.Errorf("get tagged page: %w", err)
			}
			if _, err := frontmatter.Parse(row.FrontmatterRaw); err != nil {
				outcome = tagPageSkipped
				return nil
			}
			patched, changed, err := changeTags(row.FrontmatterRaw, p.From, p.To)
			if err != nil {
				return fmt.Errorf("patch front-matter of %s: %w", id, err)
			}
			if !changed {
				return nil
			}
			// M3-T08: skip pages with an active editor; the follow-up job
			// retries after they leave.
			if !force && s.presence != nil && s.presence.Active(pgutil.FromUUID(id)) {
				outcome = tagPageDeferred
				return nil
			}
			props, propsJSON, err := marshalProperties(patched)
			if err != nil {
				return fmt.Errorf("properties of %s: %w", id, err)
			}
			if err := s.reconcilePageTags(ctx, q, pgutil.FromUUID(id), markdown.Tags(props)); err != nil {
				return err
			}
			// Last: it turns updated_at off for the rest of the transaction.
			n, err := q.UpdatePageFrontmatter(ctx, db.UpdatePageFrontmatterParams{
				ID:             id,
				FrontmatterRaw: patched,
				Properties:     propsJSON,
				Version:        row.Version,
			})
			if err != nil {
				return fmt.Errorf("rewrite tagged page: %w", err)
			}
			if n == 0 {
				return errTaggedPageSaved
			}
			outcome = tagPageRewritten
			return nil
		})
		if errors.Is(err, errTaggedPageSaved) {
			continue // rewrite the new front-matter instead
		}
		return outcome, err
	}
}

// errTaggedPageSaved rolls a rewrite back when a save came in between.
var errTaggedPageSaved = errors.New("page saved during the tag change")

// changeTags applies the change to the front-matter's tags: entries naming
// from become to, or go when to is empty (a delete), and entries naming to
// collapse into the first one. Every other entry stays as written, also
// those the tag rule rejects. changed is false when no entry named from
// needed a change; the text is then the input.
func changeTags(fm, from, to string) (patched string, changed bool, err error) {
	seen := false
	patched, err = frontmatter.EditStrings(fm, "tags", func(entry string) (string, bool) {
		name := strings.TrimSpace(entry)
		isFrom := strings.EqualFold(name, from)
		if !isFrom && (to == "" || !strings.EqualFold(name, to)) {
			return entry, true
		}
		if isFrom && name != to {
			changed = true
		}
		if to == "" || seen {
			return "", false
		}
		seen = true
		if isFrom && name != to {
			return to, true
		}
		return entry, true
	})
	if err != nil || !changed {
		return fm, false, err
	}
	return patched, true, nil
}
