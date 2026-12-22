package page

// Page revisions (M3-T04, specs/database.md §5.1): every content save
// records a revision inside the save transaction, coalescing rapid edits by
// the same author into the burst's newest revision row. Reads and restore
// (M3-T05a, specs/api.md §2.7) live here too.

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
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// revisionCoalesceWindow bounds a coalescing burst: saves within 10 minutes
// of the burst's first revision by the same author update that row instead
// of inserting (specs/database.md §5.1).
const revisionCoalesceWindow = 10 * time.Minute

// recordRevision snapshots a just-saved page. When the newest live revision
// has the same author and was created within the coalescing window, that row
// takes the new snapshot (page_version included); otherwise a new row is
// inserted. q must be the save transaction's Queries.
func (s *Service) recordRevision(
	ctx context.Context,
	q *db.Queries,
	pageID uuid.UUID,
	pageVersion int,
	title, frontmatterRaw, contentMD string,
	author uuid.UUID,
) error {
	latest, err := q.LatestLivePageRevision(ctx, pgutil.UUID(pageID))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	coalesce := err == nil &&
		latest.AuthorID.Valid &&
		pgutil.FromUUID(latest.AuthorID) == author &&
		latest.CreatedAt.Valid &&
		time.Since(latest.CreatedAt.Time) < revisionCoalesceWindow
	if coalesce {
		return q.UpdatePageRevision(ctx, db.UpdatePageRevisionParams{
			ID:             latest.ID,
			PageVersion:    int32(pageVersion),
			Title:          title,
			FrontmatterRaw: frontmatterRaw,
			ContentMd:      contentMD,
		})
	}
	return q.InsertPageRevision(ctx, db.InsertPageRevisionParams{
		PageID:         pgutil.UUID(pageID),
		PageVersion:    int32(pageVersion),
		Title:          title,
		FrontmatterRaw: frontmatterRaw,
		ContentMd:      contentMD,
		AuthorID:       pgutil.UUID(author),
	})
}

// Revision read types (M3-T05a, specs/api.md §2.7).

// RevisionAuthor identifies who saved the snapshot; nil when the revision
// has no recorded author.
type RevisionAuthor struct {
	ID          uuid.UUID
	DisplayName string
}

// RevisionSummary is a list entry: what the snapshot is, who took it.
type RevisionSummary struct {
	ID          uuid.UUID
	PageVersion int
	Title       string
	Author      *RevisionAuthor
	CreatedAt   time.Time
}

// Revision is a full snapshot: the summary plus the saved state.
type Revision struct {
	RevisionSummary
	FrontmatterRaw string
	ContentMD      string
}

const (
	defaultRevisionPageSize = 50
	revisionPagesMax        = 200
)

// ListRevisions returns the page's revision summaries, newest first,
// cursor-paged (specs/api.md §1.3). The cursor is the opaque base64url of
// "createdAt,id" of the last returned row.
func (s *Service) ListRevisions(ctx context.Context, actor auth.User, pageID uuid.UUID, limit int, cursor string) ([]RevisionSummary, string, error) {
	q := db.New(s.pool)
	if _, err := q.GetPage(ctx, pgutil.UUID(pageID)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", ErrNotFound
		}
		return nil, "", fmt.Errorf("get page: %w", err)
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable, err := checker.CanReadPage(ctx, pageID)
	if err != nil {
		return nil, "", err
	}
	if !readable {
		return nil, "", ErrNotFound
	}
	if limit <= 0 || limit > revisionPagesMax {
		limit = defaultRevisionPageSize
	}
	var cursorCreatedAt pgtype.Timestamptz
	var cursorID pgtype.UUID
	if cursor != "" {
		at, id, err := decodeRevisionCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		cursorCreatedAt = pgutil.TimestamptzPtr(&at)
		cursorID = pgutil.UUID(id)
	}
	rows, err := q.ListPageRevisions(ctx, db.ListPageRevisionsParams{
		PageID:          pgutil.UUID(pageID),
		CursorCreatedAt: cursorCreatedAt,
		CursorID:        cursorID,
		LimitRows:       int32(limit + 1),
	})
	if err != nil {
		return nil, "", fmt.Errorf("list revisions: %w", err)
	}
	items := make([]RevisionSummary, 0, len(rows))
	for _, r := range rows {
		items = append(items, revisionSummaryFrom(r.ID, r.CreatedAt, r.PageVersion, r.Title, r.AuthorID, r.AuthorDisplayName))
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := rows[limit-1]
		next = encodeRevisionCursor(last.CreatedAt.Time, pgutil.FromUUID(last.ID))
	}
	return items, next, nil
}

// GetRevision returns one full revision of the page; ErrNotFound when the
// revision does not exist or belongs to another page.
func (s *Service) GetRevision(ctx context.Context, actor auth.User, pageID, revisionID uuid.UUID) (Revision, error) {
	q := db.New(s.pool)
	if _, err := q.GetPage(ctx, pgutil.UUID(pageID)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Revision{}, ErrNotFound
		}
		return Revision{}, fmt.Errorf("get page: %w", err)
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable, err := checker.CanReadPage(ctx, pageID)
	if err != nil {
		return Revision{}, err
	}
	if !readable {
		return Revision{}, ErrNotFound
	}
	row, err := q.GetPageRevision(ctx, pgutil.UUID(revisionID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Revision{}, ErrNotFound
		}
		return Revision{}, fmt.Errorf("get revision: %w", err)
	}
	if pgutil.FromUUID(row.PageID) != pageID {
		return Revision{}, ErrNotFound
	}
	summary := revisionSummaryFrom(row.ID, row.CreatedAt, row.PageVersion, row.Title, row.AuthorID, row.AuthorDisplayName)
	return Revision{
		RevisionSummary: summary,
		FrontmatterRaw:  row.FrontmatterRaw,
		ContentMD:       row.ContentMd,
	}, nil
}

// RestoreRevision saves a revision's state over the current page: a normal
// save, so the version bumps and a revision is recorded (coalescing applies,
// specs/database.md §5.1). If-Match rules are the save pipeline's.
func (s *Service) RestoreRevision(ctx context.Context, actor auth.User, pageID, revisionID uuid.UUID, ifVersion int) (Page, error) {
	rev, err := s.GetRevision(ctx, actor, pageID, revisionID)
	if err != nil {
		return Page{}, err
	}
	row, err := db.New(s.pool).GetPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Page{}, ErrNotFound
		}
		return Page{}, fmt.Errorf("get page: %w", err)
	}
	return s.Update(ctx, actor, pageID, ifVersion, UpdateInput{
		Title:          rev.Title,
		Icon:           derefText(row.Icon),
		FrontmatterRaw: rev.FrontmatterRaw,
		ContentMD:      rev.ContentMD,
	})
}

func revisionSummaryFrom(id pgtype.UUID, createdAt pgtype.Timestamptz, pageVersion int32, title string, authorID pgtype.UUID, displayName pgtype.Text) RevisionSummary {
	summary := RevisionSummary{
		ID:          pgutil.FromUUID(id),
		PageVersion: int(pageVersion),
		Title:       title,
		CreatedAt:   createdAt.Time,
	}
	if authorID.Valid {
		summary.Author = &RevisionAuthor{ID: pgutil.FromUUID(authorID), DisplayName: displayName.String}
	}
	return summary
}

// encodeRevisionCursor and decodeRevisionCursor are the opaque revisions
// cursor: base64url of "createdAt,id" (specs/api.md §1.3 keyset transport).
func encodeRevisionCursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "," + id.String()))
}

func decodeRevisionCursor(s string) (time.Time, uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode revision cursor %q: %w: %w", s, ErrInvalidCursor, err)
	}
	text, idText, found := strings.Cut(string(b), ",")
	if !found {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode revision cursor %q: %w", s, ErrInvalidCursor)
	}
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode revision cursor %q: %w: %w", s, ErrInvalidCursor, err)
	}
	id, err := uuid.Parse(idText)
	if err != nil {
		return time.Time{}, uuid.Nil, fmt.Errorf("decode revision cursor %q: %w: %w", s, ErrInvalidCursor, err)
	}
	return at, id, nil
}

// derefText maps a nullable text column to a plain string (NULL is "").
func derefText(t pgtype.Text) string {
	return t.String
}
