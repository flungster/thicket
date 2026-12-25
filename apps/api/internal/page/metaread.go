package page

// Read endpoints for links, tags and favorites (specs/api.md §2.6,
// task M2-T09a). Permissions are applied in SQL: only pages whose space is
// in the caller's readable set are returned (architecture.md §8 rule 1).

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/fracindex"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

const (
	// defaultTagPageSize and tagPagesMax are the list default and maximum
	// page size (specs/api.md §1.3).
	defaultTagPageSize = 50
	tagPagesMax        = 200
	// snippetPad is the character window the backlink snippet keeps around
	// the link text, on each side.
	snippetPad = 80
)

// Backlink is one source page that links to a target, with a snippet of
// the source content around the link text.
type Backlink struct {
	Page    Page
	Snippet string
}

// TagCount is a tag name with its visible page count.
type TagCount struct {
	Name      string
	PageCount int
}

// readableScope lists the spaces the actor can read.
func (s *Service) readableScope(ctx context.Context, actor auth.User) ([]uuid.UUID, error) {
	return authz.ReadableSpaceIDs(ctx, db.New(s.pool), actor.ID, actor.Role == ref.UserRoleAdmin)
}

// summaryRow is the column shape every summary-shaped query row shares;
// the sqlc rows are generated types, so callers map them into this named
// struct instead of eight positional arguments.
type summaryRow struct {
	id           pgtype.UUID
	spaceID      pgtype.UUID
	parentID     pgtype.UUID
	position     string
	title        string
	icon         pgtype.Text
	updatedAt    pgtype.Timestamptz
	hasChildren  bool
	isCollection bool
}

// summaryPage packs a summary-shaped row into a domain Page; only the
// PageSummary fields are filled.
func summaryPage(r summaryRow) Page {
	return Page{
		ID:           pgutil.FromUUID(r.id),
		SpaceID:      pgutil.FromUUID(r.spaceID),
		ParentID:     pgutil.Ptr(r.parentID),
		Title:        r.title,
		Icon:         pgutil.TextPtr(r.icon),
		Position:     r.position,
		UpdatedAt:    r.updatedAt.Time,
		HasChildren:  r.hasChildren,
		IsCollection: r.isCollection,
	}
}

// SummaryFromHit maps a search hit row to the API page summary, reusing
// the row packing and the single domain-to-API mapper.
func SummaryFromHit(r db.HitPagesRow) openapi.PageSummary {
	return ToAPISummary(summaryPage(summaryRow{
		id:           r.ID,
		spaceID:      r.SpaceID,
		parentID:     r.ParentID,
		position:     r.Position,
		title:        r.Title,
		icon:         r.Icon,
		updatedAt:    r.UpdatedAt,
		hasChildren:  r.HasChildren,
		isCollection: r.IsCollection.Bool,
	}))
}

// Backlinks lists the live pages that link to pageID, newest source first,
// restricted to pages the actor can read. The snippet is a plain-text
// window of the source content around the link text (HTML-escaped); it is
// empty when the link text does not occur in the content.
func (s *Service) Backlinks(ctx context.Context, actor auth.User, pageID uuid.UUID) ([]Backlink, error) {
	q := db.New(s.pool)
	// [viewer] on the target itself: unknown, deleted and unreadable
	// pages all answer ErrNotFound (api.md §2.6, §1.6).
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable, err := checker.CanReadPage(ctx, pageID)
	if err != nil {
		return nil, fmt.Errorf("check target page: %w", err)
	}
	if !readable {
		return nil, ErrNotFound
	}
	scope, err := s.readableScope(ctx, actor)
	if err != nil {
		return nil, err
	}
	sources, err := q.BacklinkSources(ctx, db.BacklinkSourcesParams{
		TargetPageID: pgutil.UUID(pageID),
		ScopeIds:     pgutil.Array(scope),
	})
	if err != nil {
		return nil, fmt.Errorf("backlinks: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(sources))
	titles := make(map[uuid.UUID]string, len(sources))
	for _, src := range sources {
		id := pgutil.FromUUID(src.ID)
		ids = append(ids, id)
		titles[id] = src.LinkTitle
	}
	rows, err := s.HitRows(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Backlink, 0, len(sources))
	for _, src := range sources {
		id := pgutil.FromUUID(src.ID)
		row, ok := rows[id]
		if !ok {
			continue // vanished between the two reads
		}
		p := summaryPage(summaryRow{
			id: row.ID, spaceID: row.SpaceID, parentID: row.ParentID, position: row.Position,
			title: row.Title, icon: row.Icon, updatedAt: row.UpdatedAt, hasChildren: row.HasChildren,
			isCollection: row.IsCollection.Bool,
		})
		out = append(out, Backlink{
			Page:    p,
			Snippet: linkSnippet(row.ContentMd, titles[id]),
		})
	}
	return out, nil
}

// linkSnippet carves an HTML-escaped window of content around the first
// case-insensitive occurrence of title. No occurrence means no snippet.
// The match is found rune by rune (case folding can change byte lengths)
// and the pad window is cut at rune boundaries, so the snippet is
// always valid UTF-8.
func linkSnippet(contentMD, title string) string {
	if title == "" {
		return ""
	}
	start, end, ok := foldIndex(contentMD, title)
	if !ok {
		return ""
	}
	start = max(start-snippetPad, 0)
	for start > 0 && !utf8.RuneStart(contentMD[start]) {
		start++
	}
	end = min(end+snippetPad, len(contentMD))
	for end < len(contentMD) && !utf8.RuneStart(contentMD[end]) {
		end++
	}
	window := contentMD[start:end]
	if start > 0 {
		window = "…" + window
	}
	if end < len(contentMD) {
		window += "…"
	}
	return html.EscapeString(window)
}

// foldIndex finds the first case-insensitive occurrence of sub in s,
// comparing rune by rune with unicode.EqualFold (strings.ToLower changes
// byte lengths for some runes). It returns the byte offsets of the
// match in s.
func foldIndex(s, sub string) (start, end int, ok bool) {
	tr := []rune(sub)
	if len(tr) == 0 {
		return 0, 0, true
	}
	var runes []rune
	var offsets []int
	for i, r := range s {
		runes = append(runes, r)
		offsets = append(offsets, i)
	}
	if len(tr) > len(runes) {
		return 0, 0, false
	}
	for i := 0; i+len(tr) <= len(runes); i++ {
		m := true
		for j, r := range tr {
			if !strings.EqualFold(string(runes[i+j]), string(r)) {
				m = false
				break
			}
		}
		if !m {
			continue
		}
		last := i + len(tr) - 1
		return offsets[i], offsets[last] + utf8.RuneLen(runes[last]), true
	}
	return 0, 0, false
}

// Tags lists the tags with the number of readable pages carrying them.
func (s *Service) Tags(ctx context.Context, actor auth.User) ([]TagCount, error) {
	scope, err := s.readableScope(ctx, actor)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(s.pool).ListTags(ctx, pgutil.Array(scope))
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	out := make([]TagCount, 0, len(rows))
	for _, r := range rows {
		out = append(out, TagCount{Name: r.Name, PageCount: int(r.PageCount)})
	}
	return out, nil
}

// TagPages lists the readable pages carrying the tag, in tagged order,
// cursor-paged on page_tags.id (API§1.3). The cursor is the base64url
// encoding of the last returned page_tags row's uuid — opaque to clients;
// an empty cursor starts from the beginning.
func (s *Service) TagPages(ctx context.Context, actor auth.User, name string, limit int, cursor string) ([]Page, string, error) {
	if limit <= 0 || limit > tagPagesMax {
		limit = defaultTagPageSize
	}
	scope, err := s.readableScope(ctx, actor)
	if err != nil {
		return nil, "", err
	}
	var cursorID pgtype.UUID
	if cursor != "" {
		id, err := decodeTagCursor(cursor)
		if err != nil {
			return nil, "", fmt.Errorf("tag pages cursor: %w", err)
		}
		cursorID = pgutil.UUID(id)
	}
	rows, err := db.New(s.pool).PagesByTag(ctx, db.PagesByTagParams{
		Name:      name,
		ScopeIds:  pgutil.Array(scope),
		CursorID:  cursorID,
		LimitRows: int32(limit + 1),
	})
	if err != nil {
		return nil, "", fmt.Errorf("tag pages: %w", err)
	}
	pages := make([]Page, 0, len(rows))
	for _, r := range rows {
		pages = append(pages, summaryPage(summaryRow{
			id: r.ID, spaceID: r.SpaceID, parentID: r.ParentID, position: r.Position,
			title: r.Title, icon: r.Icon, updatedAt: r.UpdatedAt, hasChildren: r.HasChildren,
			isCollection: r.IsCollection.Bool,
		}))
	}
	next := ""
	if len(pages) > limit {
		pages = pages[:limit]
		next = encodeTagCursor(pgutil.FromUUID(rows[limit-1].LinkID))
	}
	return pages, next, nil
}

// encodeTagCursor and decodeTagCursor are the opaque tag-pages cursor:
// base64url of the page_tags uuid (api.md §1.3), the same encoding as the
// search cursor's transport.
func encodeTagCursor(linkID uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(linkID.String()))
}

func decodeTagCursor(s string) (uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return uuid.Nil, fmt.Errorf("decode tag cursor %q: %w: %w", s, ErrInvalidCursor, err)
	}
	id, err := uuid.Parse(string(b))
	if err != nil {
		return uuid.Nil, fmt.Errorf("decode tag cursor %q: %w: %w", s, ErrInvalidCursor, err)
	}
	return id, nil
}

// Favorites lists the actor's favorited pages, by favorite position,
// restricted to pages that are still live and readable.
func (s *Service) Favorites(ctx context.Context, actor auth.User) ([]Page, error) {
	scope, err := s.readableScope(ctx, actor)
	if err != nil {
		return nil, err
	}
	rows, err := db.New(s.pool).ListFavorites(ctx, db.ListFavoritesParams{
		UserID:   pgutil.UUID(actor.ID),
		ScopeIds: pgutil.Array(scope),
	})
	if err != nil {
		return nil, fmt.Errorf("list favorites: %w", err)
	}
	pages := make([]Page, 0, len(rows))
	for _, r := range rows {
		pages = append(pages, summaryPage(summaryRow{
			id: r.PageID, spaceID: r.SpaceID, parentID: r.ParentID, position: r.Position,
			title: r.Title, icon: r.Icon, updatedAt: r.UpdatedAt, hasChildren: r.HasChildren,
			isCollection: r.IsCollection.Bool,
		}))
	}
	return pages, nil
}

// AddFavorite favorites pageID for the actor, appending it at the end.
// Repeating the call is a no-op. A page that is unknown, deleted or not
// readable by the actor is ErrNotFound: the response must not reveal that
// an unreadable page exists (api.md §1.6).
func (s *Service) AddFavorite(ctx context.Context, actor auth.User, pageID uuid.UUID) error {
	q := db.New(s.pool)
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable, err := checker.CanReadPage(ctx, pageID)
	if err != nil {
		return fmt.Errorf("check page: %w", err)
	}
	if !readable {
		return ErrNotFound
	}
	last, err := q.LastFavoritePosition(ctx, pgutil.UUID(actor.ID))
	if err != nil {
		return fmt.Errorf("last favorite position: %w", err)
	}
	position, err := fracindex.KeyBetween(last, "")
	if err != nil {
		return fmt.Errorf("favorite position: %w", err)
	}
	found, err := q.FindFavorite(ctx, db.FindFavoriteParams{
		UserID: pgutil.UUID(actor.ID),
		PageID: pgutil.UUID(pageID),
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if err := q.InsertFavorite(ctx, db.InsertFavoriteParams{
			UserID:   pgutil.UUID(actor.ID),
			PageID:   pgutil.UUID(pageID),
			Position: position,
		}); err != nil {
			return fmt.Errorf("insert favorite: %w", err)
		}
		return nil
	case err != nil:
		return fmt.Errorf("find favorite: %w", err)
	case found.DeletedAt.Valid:
		// Reviving re-appends: the favorite takes the new end position.
		if err := q.ReviveFavorite(ctx, db.ReviveFavoriteParams{
			ID:       found.ID,
			Position: position,
		}); err != nil {
			return fmt.Errorf("revive favorite: %w", err)
		}
	}
	return nil // already live: repeats are ignored (API§2.6)
}

// RemoveFavorite unfavorites pageID for the actor. Removing something that
// is not favorited is a no-op (204 either way).
func (s *Service) RemoveFavorite(ctx context.Context, actor auth.User, pageID uuid.UUID) error {
	if err := db.New(s.pool).SoftDeleteFavorite(ctx, db.SoftDeleteFavoriteParams{
		UserID: pgutil.UUID(actor.ID),
		PageID: pgutil.UUID(pageID),
	}); err != nil {
		return fmt.Errorf("remove favorite: %w", err)
	}
	return nil
}

// HitRows re-reads page rows (with content) in the given order, keyed by
// page id, through the HitPages query (owned here per standards §5; the
// search service reuses it).
func (s *Service) HitRows(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]db.HitPagesRow, error) {
	out := map[uuid.UUID]db.HitPagesRow{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.New(s.pool).HitPages(ctx, pgutil.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("hit pages: %w", err)
	}
	for _, r := range rows {
		out[pgutil.FromUUID(r.ID)] = r
	}
	return out, nil
}
