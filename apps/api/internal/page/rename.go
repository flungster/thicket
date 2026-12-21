package page

// Rename propagation (M2-T05, specs/markdown.md §3.1): a title change
// enqueues a RENAME_LINKS job in the update's transaction; the handler
// rewrites the display text of resolved links in linking pages
// ([[Old|id]] → [[New|id]]), anchored on the target UUID, without bumping
// version or creating revisions. Pages with active presence are skipped
// and retried in 10 min (max 6) once presence exists (M3); until then no
// page is skipped.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
)

// renamePayload is the RENAME_LINKS job payload.
type renamePayload struct {
	PageID   string `json:"pageId"`
	OldTitle string `json:"oldTitle"`
	NewTitle string `json:"newTitle"`
}

// RenameLinksHandler is the job handler for RENAME_LINKS; the signature
// matches job.Handler so the wiring can register it directly. UpdatePageBody
// must run as its own statement in autocommit (as the worker does): its
// set_updated_at opt-out is transaction-local, so a shared transaction
// would leak the opt-out into later updates.
func (s *Service) RenameLinksHandler(ctx context.Context, q *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
	var p renamePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("decode rename payload: %w", err)
	}
	target, err := uuid.Parse(p.PageID)
	if err != nil {
		return nil, fmt.Errorf("rename payload pageId: %w", err)
	}

	ids, err := q.LinkingPageIDs(ctx, pgutil.UUID(target))
	if err != nil {
		return nil, fmt.Errorf("linking pages: %w", err)
	}
	var rewritten int
	for _, src := range ids {
		row, err := q.GetPage(ctx, src)
		if err != nil {
			return nil, fmt.Errorf("get linking page: %w", err)
		}
		body, changed := rewriteResolvedLinks(row.ContentMd, target, p.NewTitle)
		if !changed {
			continue
		}
		// M3: skip pages with active presence and retry later.
		if err := q.UpdatePageBody(ctx, db.UpdatePageBodyParams{
			ID:        src,
			ContentMd: body,
		}); err != nil {
			return nil, fmt.Errorf("rewrite linking page: %w", err)
		}
		rewritten++
	}
	return json.RawMessage(fmt.Sprintf(`{"rewritten":%d}`, rewritten)), nil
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
// display group is everything up to the separator.
func rewriteResolvedLinks(body string, target uuid.UUID, newTitle string) (string, bool) {
	display := displayTitle(newTitle)
	re := regexp.MustCompile(`(?i)\[\[([^\[\]|]*)\|` + regexp.QuoteMeta(target.String()) + `\]\]`)
	changed := false
	out := re.ReplaceAllStringFunc(body, func(string) string {
		changed = true
		return "[[" + display + "|" + target.String() + "]]"
	})
	return out, changed
}
