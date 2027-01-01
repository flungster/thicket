package page

// The TAG_CHANGE job (V1.2-T13b, API§2.6 "Tag changes"): move every live
// page that carries one tag to another, or to none. Rename, merge and delete
// are the same work. The old tag's row stays live until no page carries it,
// so a run that died partway finds the pages that are left when it is
// retried. The presence skip and deferral timing follow rename propagation
// (M2-T05, M3-T08); rewrites bump no version and write no revision, and a
// concurrent save wins.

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
	// The first run takes the pages that carry the tag, a follow-up the ones
	// its predecessor deferred, whatever they were saved with since.
	ids := make([]pgtype.UUID, 0, len(p.PageIDs))
	for _, id := range p.PageIDs {
		ids = append(ids, pgutil.UUID(id))
	}
	if p.Attempt == 0 {
		var err error
		if ids, err = q.TagChangePages(ctx, p.From); err != nil {
			return nil, fmt.Errorf("list tagged pages: %w", err)
		}
	}
	force := p.Attempt >= tagChangePresenceMax
	var rewritten, skipped int
	var deferred []uuid.UUID
	for _, id := range ids {
		outcome, err := s.rewriteTaggedPage(ctx, id, p, force)
		if err != nil {
			return nil, err
		}
		switch outcome {
		case tagPageRewritten:
			rewritten++
		case tagPageDeferred:
			deferred = append(deferred, pgutil.FromUUID(id))
		case tagPageSkipped:
			skipped++
		case tagPageUnchanged:
		}
	}
	if err := s.finishTagChange(ctx, p, deferred); err != nil {
		return nil, err
	}
	return json.RawMessage(fmt.Sprintf(`{"rewritten":%d,"deferred":%d,"skipped":%d}`,
		rewritten, len(deferred), skipped)), nil
}

// finishTagChange settles the two tag rows after the pages and queues the
// follow-up for the deferred ones.
func (s *Service) finishTagChange(ctx context.Context, p tagChangePayload, deferred []uuid.UUID) error {
	return database.InTx(ctx, s.pool, func(tx pgx.Tx, q *db.Queries) error {
		p, err := currentTagChange(ctx, q, p)
		if err != nil {
			return err
		}
		if p.To != "" {
			if err := q.RespellTag(ctx, p.To); err != nil {
				return fmt.Errorf("respell tag: %w", err)
			}
		}
		// The old tag goes once no live page carries it (API§2.6).
		if err := q.SoftDeleteTagIfUnused(ctx, p.From); err != nil {
			return fmt.Errorf("delete tag row: %w", err)
		}
		if len(deferred) == 0 {
			return nil
		}
		next := tagChangePayload{From: p.From, To: p.To, Attempt: p.Attempt + 1, PageIDs: deferred}
		if _, err := job.Enqueue(ctx, tx, ref.JobKindTagChange, next,
			time.Now().UTC().Add(tagChangePresenceDelay)); err != nil {
			return fmt.Errorf("enqueue tag change retry: %w", err)
		}
		return nil
	})
}

// currentTagChange rereads the running job's payload, which a later change
// may have retargeted since the run started (enqueueTagChange). The payload
// then stands until the caller's transaction ends.
func currentTagChange(ctx context.Context, q *db.Queries, p tagChangePayload) (tagChangePayload, error) {
	id, ok := job.JobID(ctx)
	if !ok {
		return p, nil // not run by the worker
	}
	payload, err := q.LockTagChangePayload(ctx, id)
	if err != nil {
		return p, fmt.Errorf("reread tag change payload: %w", err)
	}
	var current tagChangePayload
	if err := json.Unmarshal(payload, &current); err != nil {
		return p, fmt.Errorf("decode tag change payload: %w", err)
	}
	return current, nil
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
// The row is locked from the read on: a concurrent save or tag change comes
// before the read or after the commit, and a save that comes after still wins
// because the version has not moved.
func (s *Service) rewriteTaggedPage(ctx context.Context, id pgtype.UUID, p tagChangePayload, force bool) (tagPageOutcome, error) {
	outcome := tagPageUnchanged
	err := database.InTx(ctx, s.pool, func(_ pgx.Tx, q *db.Queries) error {
		row, err := q.LockPage(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // trashed since it was listed
		}
		if err != nil {
			return fmt.Errorf("get tagged page: %w", err)
		}
		p, err := currentTagChange(ctx, q, p)
		if err != nil {
			return err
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
			return fmt.Errorf("rewrite tagged page %s: version %d is gone", id, row.Version)
		}
		outcome = tagPageRewritten
		return nil
	})
	return outcome, err
}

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
