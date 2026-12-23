package page

// Link and tag reconciliation for page saves (M2-T03). The save writes the
// page row, then inside the same transaction extracts the links and tags
// from the new body (internal/markdown), resolves unresolved titles
// (specs/markdown.md §3.1) and diffs the result against the derived rows
// (specs/database.md §11.6): insert missing, soft-delete removed, clear
// deleted_at on re-add (the natural key of specs/database.md §4.2).

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/markdown"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// linkKey is the natural key of page_links minus the source page
// (specs/database.md §4.2): kind, target and title as written. The target
// is the UUID's string form ("" when unresolved) so keys compare by value.
type linkKey struct {
	kind   ref.LinkKind
	target string
	title  string
}

func makeLinkKey(l markdown.Link) linkKey {
	target := ""
	if l.TargetID != nil {
		target = l.TargetID.String()
	}
	return linkKey{kind: l.Kind, target: target, title: l.Title}
}

func rowLinkKey(r db.PageLink) linkKey {
	target := ""
	if r.TargetPageID.Valid {
		target = pgutil.FromUUID(r.TargetPageID).String()
	}
	return linkKey{kind: r.LinkKindKey, target: target, title: r.TargetTitle}
}

// reconcileLinks extracts and records everything the saved body says: the
// page's own links and tags. q must be the save transaction's Queries.
func (s *Service) reconcileLinks(ctx context.Context, q *db.Queries, actor auth.User, pageID uuid.UUID, spaceID uuid.UUID, contentMD string, properties map[string]any) error {
	extracted := markdown.Extract(contentMD, properties)
	if err := s.reconcilePageLinks(ctx, q, actor, pageID, spaceID, extracted.Links); err != nil {
		return err
	}
	return s.reconcilePageTags(ctx, q, pageID, extracted.Tags)
}

// reconcilePageLinks resolves the page's unresolved titles, then diffs the
// links against page_links.
func (s *Service) reconcilePageLinks(ctx context.Context, q *db.Queries, actor auth.User, pageID, spaceID uuid.UUID, links []markdown.Link) error {
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable := spaceCache{}

	// Resolution first (specs/markdown.md §3.1), then deduplicate: the
	// live-unique index stores one row per natural key.
	type keyed struct {
		key  linkKey
		link markdown.Link
	}
	var wanted []keyed
	seen := map[linkKey]bool{}
	for _, l := range links {
		if l.TargetID != nil {
			// A uuid naming no page is recorded unresolved, never retargeted
			// by title. A view fence has no title to keep, so it is dropped.
			exists, err := q.PageRowExists(ctx, pgutil.UUID(*l.TargetID))
			if err != nil {
				return fmt.Errorf("check link target: %w", err)
			}
			if !exists {
				if l.Title == "" {
					continue
				}
				l.TargetID = nil
			}
		} else {
			id, err := pickLinkTarget(ctx, q, readable.get(ctx, checker), pgutil.UUID(spaceID), l.Title)
			if err != nil {
				return fmt.Errorf("resolve %q: %w", l.Title, err)
			}
			l.TargetID = id
		}
		key := makeLinkKey(l)
		if !seen[key] {
			seen[key] = true
			wanted = append(wanted, keyed{key: key, link: l})
		}
	}

	rows, err := q.ListPageLinksForPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		return fmt.Errorf("list page links: %w", err)
	}
	live := map[linkKey]pgtype.UUID{}
	dead := map[linkKey][]pgtype.UUID{}
	for _, r := range rows {
		key := rowLinkKey(r)
		if r.DeletedAt.Valid {
			dead[key] = append(dead[key], r.ID)
		} else {
			live[key] = r.ID
		}
	}

	for _, w := range wanted {
		if _, ok := live[w.key]; ok {
			continue // already recorded
		}
		if ids := dead[w.key]; len(ids) > 0 {
			// Re-added: revive the soft-deleted row (§11.6).
			if err := q.RevivePageLink(ctx, ids[0]); err != nil {
				return fmt.Errorf("revive page link: %w", err)
			}
			continue
		}
		if err := q.InsertPageLink(ctx, db.InsertPageLinkParams{
			SourcePageID: pgutil.UUID(pageID),
			TargetPageID: nullUUIDPtr(w.link.TargetID),
			TargetTitle:  w.link.Title,
			LinkKindKey:  w.link.Kind,
		}); err != nil {
			return fmt.Errorf("insert page link: %w", err)
		}
	}
	for key, id := range live {
		if !seen[key] {
			if err := q.SoftDeletePageLink(ctx, id); err != nil {
				return fmt.Errorf("soft-delete page link: %w", err)
			}
		}
	}
	return nil
}

// reconcilePageTags records the page's tags: ensure each name has a live
// tags row (reviving a soft-deleted one), then diff page_tags the same way
// as page_links.
func (s *Service) reconcilePageTags(ctx context.Context, q *db.Queries, pageID uuid.UUID, names []string) error {
	var want []pgtype.UUID
	for _, name := range names {
		tag, err := q.FindTagByName(ctx, name)
		if errors.Is(err, pgx.ErrNoRows) {
			if err := q.InsertTag(ctx, name); err != nil {
				return fmt.Errorf("insert tag %q: %w", name, err)
			}
			if tag, err = q.FindTagByName(ctx, name); err != nil {
				return fmt.Errorf("find tag %q: %w", name, err)
			}
		} else if err != nil {
			return fmt.Errorf("find tag %q: %w", name, err)
		}
		if tag.DeletedAt.Valid {
			if err := q.ReviveTag(ctx, tag.ID); err != nil {
				return fmt.Errorf("revive tag %q: %w", name, err)
			}
		}
		want = append(want, tag.ID)
	}

	rows, err := q.ListPageTagsForPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		return fmt.Errorf("list page tags: %w", err)
	}
	live := map[pgtype.UUID]pgtype.UUID{} // tag -> page_tags row
	dead := map[pgtype.UUID][]pgtype.UUID{}
	for _, r := range rows {
		if r.DeletedAt.Valid {
			dead[r.TagID] = append(dead[r.TagID], r.ID)
		} else {
			live[r.TagID] = r.ID
		}
	}

	wanted := map[pgtype.UUID]bool{}
	for _, tagID := range want {
		wanted[tagID] = true
		if _, ok := live[tagID]; ok {
			continue
		}
		if ids := dead[tagID]; len(ids) > 0 {
			if err := q.RevivePageTag(ctx, ids[0]); err != nil {
				return fmt.Errorf("revive page tag: %w", err)
			}
			continue
		}
		if err := q.InsertPageTag(ctx, db.InsertPageTagParams{
			PageID: pgutil.UUID(pageID),
			TagID:  tagID,
		}); err != nil {
			return fmt.Errorf("insert page tag: %w", err)
		}
	}
	for tagID, rowID := range live {
		if !wanted[tagID] {
			if err := q.SoftDeletePageTag(ctx, rowID); err != nil {
				return fmt.Errorf("soft-delete page tag: %w", err)
			}
		}
	}
	return nil
}

// resolveTitleLinks resolves other pages' unresolved links whose title
// matches: a page that was just created or renamed into that title. Each
// link resolves inside its source page's author's read scope: the
// last editor of the source page is the author. No actor from the request
// is in play, so only unambiguous matches resolve: the unique page in the
// linking page's space, or the unique page overall.
func (s *Service) resolveTitleLinks(ctx context.Context, q *db.Queries, title string) error {
	links, err := q.ListUnresolvedLinksByName(ctx, title)
	if err != nil {
		return fmt.Errorf("list unresolved links: %w", err)
	}
	if len(links) == 0 {
		return nil
	}
	cands, err := q.PagesByLowerTitle(ctx, title)
	if err != nil {
		return fmt.Errorf("title candidates: %w", err)
	}
	// One author checker per source page; most links share it.
	authors := map[pgtype.UUID]sourceAuthor{}
	for _, l := range links {
		a, ok := authors[l.SourcePageID]
		if !ok {
			a, err = sourceAuthorReader(ctx, q, l.SourcePageID)
			if err != nil {
				return err
			}
			authors[l.SourcePageID] = a
		}
		if !a.resolved {
			// The source page has no known editor: leave the link
			// unresolved rather than guess a read scope.
			continue
		}
		target, err := pickLinkTarget(ctx, q, a.canRead, l.SourceSpaceID, title, cands...)
		if err != nil {
			return err
		}
		if target == nil {
			continue
		}
		// A resolved row for the same natural key may already exist; drop
		// the unresolved duplicate instead of violating the live-unique
		// index.
		exists, err := q.LivePageLinkWithTargetExists(ctx, db.LivePageLinkWithTargetExistsParams{
			SourcePageID: l.SourcePageID,
			LinkKindKey:  l.LinkKindKey,
			TargetPageID: pgutil.UUID(*target),
			TargetTitle:  l.TargetTitle,
		})
		if err != nil {
			return fmt.Errorf("link target check: %w", err)
		}
		if exists {
			if err := q.SoftDeletePageLink(ctx, l.ID); err != nil {
				return fmt.Errorf("drop duplicate link: %w", err)
			}
			continue
		}
		if err := q.SetPageLinkTarget(ctx, db.SetPageLinkTargetParams{
			ID:           l.ID,
			TargetPageID: pgutil.UUID(*target),
		}); err != nil {
			return fmt.Errorf("resolve link: %w", err)
		}
	}
	return nil
}

// pickLinkTarget chooses the page a title resolves to (specs/markdown.md
// §3.1): the unique live page in the linking page's space wins; failing
// that, a unique page overall. When canRead is given, only pages in spaces
// the author can read are candidates and the choice is made among them:
// resolution never crosses the read boundary. A nil canRead (no
// known author) skips the filtering. Ambiguous titles stay unresolved.
func pickLinkTarget(ctx context.Context, q *db.Queries, canRead func(pgtype.UUID) (bool, error), sourceSpace pgtype.UUID, title string, cands ...db.PagesByLowerTitleRow) (*uuid.UUID, error) {
	if len(cands) == 0 {
		var err error
		cands, err = q.PagesByLowerTitle(ctx, title)
		if err != nil {
			return nil, fmt.Errorf("title candidates: %w", err)
		}
	}
	if len(cands) == 0 {
		return nil, nil
	}
	if canRead != nil {
		var readable []db.PagesByLowerTitleRow
		for _, c := range cands {
			ok, err := canRead(c.SpaceID)
			if err != nil {
				return nil, err
			}
			if ok {
				readable = append(readable, c)
			}
		}
		cands = readable
	}
	if len(cands) == 0 {
		return nil, nil
	}
	var same []db.PagesByLowerTitleRow
	for _, c := range cands {
		if c.SpaceID == sourceSpace {
			same = append(same, c)
		}
	}
	if len(same) == 1 {
		return pgutil.Ptr(same[0].ID), nil
	}
	if len(cands) == 1 {
		return pgutil.Ptr(cands[0].ID), nil
	}
	return nil, nil
}

// sourceAuthor is a late-resolving link's author read scope: resolved is
// false when the source page's editor is unknown, and the link then stays
// unresolved.
type sourceAuthor struct {
	resolved bool
	canRead  func(pgtype.UUID) (bool, error)
}

// sourceAuthorReader builds the read-scope canRead for a late-resolving
// link: the source page's last editor (updated_by, falling back to
// created_by) is the author. When that account is soft-deleted or missing
// there is no author, and the link stays unresolved.
func sourceAuthorReader(ctx context.Context, q *db.Queries, sourcePageID pgtype.UUID) (sourceAuthor, error) {
	var out sourceAuthor
	row, err := q.LinkSourceEditor(ctx, sourcePageID)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("link source editor: %w", err)
	}
	checker := authz.New(q, pgutil.FromUUID(row.AuthorID), row.RoleKey == ref.UserRoleAdmin)
	cache := spaceCache{}
	out.resolved = true
	out.canRead = cache.get(ctx, checker)
	return out, nil
}

// fillLinks fills p.Links with the page's live outgoing links, ordered by
// title; pageId stays nil for unresolved targets and for targets the caller
// cannot read (api.md §2.4).
func (s *Service) fillLinks(ctx context.Context, q *db.Queries, actor auth.User, p *Page) error {
	rows, err := q.ListOutgoingLinks(ctx, pgutil.UUID(p.ID))
	if err != nil {
		return fmt.Errorf("outgoing links: %w", err)
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	p.Links = make([]PageLink, 0, len(rows))
	for _, r := range rows {
		pl := PageLink{Title: r.TargetTitle}
		if r.TargetPageID.Valid {
			id := pgutil.FromUUID(r.TargetPageID)
			ok, err := checker.CanReadPage(ctx, id)
			if err != nil {
				return err
			}
			if ok {
				pl.PageID = &id
			}
		}
		p.Links = append(p.Links, pl)
	}
	return nil
}

// spaceCache memoizes CanReadSpace per space within one save.
type spaceCache struct {
	m map[pgtype.UUID]bool
}

// get returns a checker-backed canRead, or nil when the checker is nil.
func (c *spaceCache) get(ctx context.Context, checker *authz.Checker) func(pgtype.UUID) (bool, error) {
	if checker == nil {
		return nil
	}
	if c.m == nil {
		c.m = map[pgtype.UUID]bool{}
	}
	return func(spaceID pgtype.UUID) (bool, error) {
		if ok, hit := c.m[spaceID]; hit {
			return ok, nil
		}
		ok, err := checker.CanReadSpace(ctx, pgutil.FromUUID(spaceID))
		if err != nil {
			return false, err
		}
		c.m[spaceID] = ok
		return ok, nil
	}
}
