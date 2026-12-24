package page

// Rename propagation (M2-T05, specs/markdown.md §3.1): a title change
// enqueues a RENAME_LINKS job in the update's transaction; the handler
// rewrites the display text of resolved links in linking pages
// ([[Old|id]] → [[New|id]]), anchored on the target UUID, without bumping
// version or creating revisions. Pages with active presence are skipped and
// retried in 10 min (max 6 deferrals, M3-T08); afterwards the rewrite goes
// through even with an editor present.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/markdown"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// renamePayload is the RENAME_LINKS job payload. Attempt counts the
// presence deferrals: each deferral enqueues a follow-up with attempt+1
// (10 min later, max 6); from the seventh run on, presence no longer
// delays the rewrite (plan M2-T05).
type renamePayload struct {
	PageID   string `json:"pageId"`
	OldTitle string `json:"oldTitle"`
	NewTitle string `json:"newTitle"`
	Attempt  int    `json:"attempt,omitempty"`
}

// Presence deferral timing (plan M2-T05): retry 10 min later, at most 6
// times, then rewrite regardless of presence.
const (
	renamePresenceDelay = 10 * time.Minute
	renamePresenceMax   = 6
)

// RenameLinksHandler is the job handler for RENAME_LINKS; the signature
// matches job.Handler so the wiring can register it directly. UpdatePageBody
// must run as its own statement in autocommit (as the worker does): its
// set_updated_at opt-out is transaction-local, so a shared transaction
// would leak the opt-out into later updates.
//
// Pages with active presence are skipped and, if anything was skipped, a
// follow-up job defers the remainder by 10 minutes (max 6 deferrals); the
// rewrite then goes through even with an editor present, so link text never
// stays stale forever.
func (s *Service) RenameLinksHandler(ctx context.Context, q *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
	var p renamePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("decode rename payload: %w", err)
	}
	target, err := uuid.Parse(p.PageID)
	if err != nil {
		return nil, fmt.Errorf("rename payload pageId: %w", err)
	}

	// The payload's title is stale when the job was deferred past a later
	// rename, so the target's current title is what gets written.
	title, err := q.CurrentPageTitle(ctx, pgutil.UUID(target))
	if errors.Is(err, pgx.ErrNoRows) {
		title = p.NewTitle
	} else if err != nil {
		return nil, fmt.Errorf("current title: %w", err)
	}

	ids, err := q.LinkingPageIDs(ctx, pgutil.UUID(target))
	if err != nil {
		return nil, fmt.Errorf("linking pages: %w", err)
	}
	force := p.Attempt >= renamePresenceMax
	var rewritten, deferred, skipped int
	for _, src := range ids {
		for {
			row, err := q.GetPage(ctx, src)
			if errors.Is(err, pgx.ErrNoRows) {
				break // trashed since it was listed
			}
			if err != nil {
				return nil, fmt.Errorf("get linking page: %w", err)
			}
			// M4 gate (markdown.md §3.1): rewrite only when the page's
			// last updater is still active and can read the renamed page;
			// otherwise the page keeps the old title.
			ok, err := s.canPropagateTo(ctx, q, row.UpdatedBy, target)
			if err != nil {
				return nil, fmt.Errorf("propagation gate: %w", err)
			}
			if !ok {
				skipped++
				break
			}
			body, changed := rewriteResolvedLinks(row.ContentMd, target, title)
			if !changed {
				break
			}
			// M3-T08: skip pages with an active editor; the follow-up job
			// retries after they leave.
			if !force && s.Presence != nil && s.Presence.Active(pgutil.FromUUID(src)) {
				deferred++
				break
			}
			n, err := q.UpdatePageBody(ctx, db.UpdatePageBodyParams{
				ID:        src,
				ContentMd: body,
				Version:   row.Version,
			})
			if err != nil {
				return nil, fmt.Errorf("rewrite linking page: %w", err)
			}
			if n > 0 {
				rewritten++
				break
			}
			// Saved in between: rewrite the new body instead.
		}
	}
	if deferred > 0 {
		next := renamePayload{
			PageID:   p.PageID,
			OldTitle: p.OldTitle,
			NewTitle: p.NewTitle,
			Attempt:  p.Attempt + 1,
		}
		if _, err := job.Enqueue(ctx, s.pool, ref.JobKindRenameLinks, next,
			time.Now().UTC().Add(renamePresenceDelay)); err != nil {
			return nil, fmt.Errorf("enqueue rename retry: %w", err)
		}
	}
	return json.RawMessage(fmt.Sprintf(`{"rewritten":%d,"deferred":%d,"skipped":%d}`,
		rewritten, deferred, skipped)), nil
}

// canPropagateTo reports whether a linking page whose last updater is
// updatedBy may receive the new title (markdown.md §3.1): the updater must
// be an active (not deleted, not disabled) user who can read the renamed
// page. A page with no recorded updater never qualifies.
func (s *Service) canPropagateTo(ctx context.Context, q *db.Queries, updatedBy pgtype.UUID, target uuid.UUID) (bool, error) {
	if !updatedBy.Valid {
		return false, nil
	}
	user, err := q.GetActiveUserForMembership(ctx, updatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // deleted or disabled: not active
	}
	if err != nil {
		return false, fmt.Errorf("load updater: %w", err)
	}
	checker := authz.New(q, pgutil.FromUUID(updatedBy), user.RoleKey == ref.UserRoleAdmin)
	return checker.CanReadPage(ctx, target)
}

// displayTitle maps the characters a wiki link cannot carry inside its
// display text to the lookalikes the editor substitutes (specs/markdown.md
// §3.1; mirrors packages/editor/src/milkdown/wiki-link.ts), so a rename
// never corrupts the linking pages' syntax.
func displayTitle(title string) string {
	return strings.NewReplacer("[", "［", "]", "］", "|", "｜").Replace(title)
}

// rewriteResolvedLinks replaces the display title of every resolved link
// to target ([[title|<target>]], embeds included) with newTitle's display
// form. Titles cannot contain [, ] or | (specs/markdown.md §3.1), so the
// display group is everything up to the separator. Matches that are not
// links to the parser (code spans and blocks) stay as they are.
func rewriteResolvedLinks(body string, target uuid.UUID, newTitle string) (string, bool) {
	display := displayTitle(newTitle)
	// The optional backslash is a table's escaped separator; it stays.
	re := regexp.MustCompile(`(?i)\[\[[^\[\]|]*?(\\?\|)` + regexp.QuoteMeta(target.String()) + `\]\]`)
	links := markdown.LinkOffsets(body)
	var out strings.Builder
	last := 0
	for _, m := range re.FindAllStringSubmatchIndex(body, -1) {
		if !links[m[0]] {
			continue // inside code: not a link
		}
		out.WriteString(body[last:m[0]])
		out.WriteString("[[" + display + body[m[2]:m[3]] + target.String() + "]]")
		last = m[1]
	}
	if last == 0 {
		return body, false
	}
	out.WriteString(body[last:])
	return out.String(), true
}
