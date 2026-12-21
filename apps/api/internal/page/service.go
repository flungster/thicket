// Package page implements the page tree: positions via fracindex,
// breadcrumbs, versioned writes and subtree cascades (specs/api.md §1.4,
// §2.4; specs/database.md §3.1). Access decisions live in internal/authz.
package page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/fracindex"
	"github.com/flungster/thicket/apps/api/internal/frontmatter"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Domain errors, mapped to HTTP statuses by the handlers.
var (
	// ErrNotFound covers "does not exist" and "exists but is not visible":
	// inaccessible resources are 404, not 403 (specs/api.md §1.6).
	ErrNotFound = errors.New("page not found")
	// ErrForbidden is for visible resources the caller may not change (403).
	ErrForbidden = errors.New("not allowed")
	// ErrVersionConflict is the stale If-Match on versioned writes: 409
	// VERSION_CONFLICT (specs/api.md §1.4).
	ErrVersionConflict = errors.New("version conflict")
	// ErrFrontmatterInvalid is the 400 case of the save pipeline: the
	// front-matter is not parseable YAML.
	ErrFrontmatterInvalid = errors.New("invalid front-matter")
)

// Page is a page as services and handlers see it.
type Page struct {
	ID             uuid.UUID
	SpaceID        uuid.UUID
	ParentID       *uuid.UUID
	Title          string
	Icon           *string
	Position       string
	FrontmatterRaw string
	Properties     map[string]any
	ContentMD      string
	Version        int
	CreatedBy      *uuid.UUID
	UpdatedBy      *uuid.UUID
	CreatedAt      time.Time
	UpdatedAt      time.Time
	Breadcrumbs    []Breadcrumb
}

// Breadcrumb is one ancestor of a page, outermost first (specs/api.md §1.7).
type Breadcrumb struct {
	ID    uuid.UUID
	Title string
	Icon  *string
}

// CreateInput is a validated create request. AfterID, when set, places the
// page directly after that sibling; otherwise the page is appended last.
type CreateInput struct {
	SpaceID        uuid.UUID
	ParentID       *uuid.UUID
	Title          string
	Icon           string
	AfterID        *uuid.UUID
	FrontmatterRaw string
	ContentMD      string
}

// Service owns page CRUD.
type Service struct {
	pool *pgxpool.Pool
}

// New builds the page service.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Create inserts a page among its siblings (after AfterID, or last) and
// returns it. The front-matter is parsed for the properties column; invalid
// YAML is ErrFrontmatterInvalid.
func (s *Service) Create(ctx context.Context, actor auth.User, in CreateInput) (Page, error) {
	q := db.New(s.pool)

	if err := s.checkCreate(ctx, q, actor, in); err != nil {
		return Page{}, err
	}
	properties, err := marshalProperties(in.FrontmatterRaw)
	if err != nil {
		return Page{}, err
	}

	// The sibling position is advisory: a concurrent insert may have taken
	// it, so retry once with a freshly computed key (plan M1-T08).
	var row db.Page
	for attempt := 0; attempt < 2; attempt++ {
		position, err := s.nextPosition(ctx, q, in)
		if err != nil {
			return Page{}, err
		}
		row, err = q.CreatePage(ctx, db.CreatePageParams{
			SpaceID:        pgUUID(in.SpaceID),
			ParentID:       nullUUIDPtr(in.ParentID),
			Position:       position,
			Title:          in.Title,
			Icon:           textParam(in.Icon),
			FrontmatterRaw: in.FrontmatterRaw,
			Properties:     properties,
			ContentMd:      in.ContentMD,
			CreatedBy:      pgUUID(actor.ID),
			UpdatedBy:      pgUUID(actor.ID),
		})
		if err == nil {
			return s.fromRow(ctx, q, actor, row, nil)
		}
		if !isUniqueViolation(err) {
			return Page{}, fmt.Errorf("create page: %w", err)
		}
	}
	return Page{}, fmt.Errorf("create page: position keeps losing the race")
}

// checkCreate enforces space and parent access before any write.
func (s *Service) checkCreate(ctx context.Context, q *db.Queries, actor auth.User, in CreateInput) error {
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	ok, err := checker.CanEditSpace(ctx, in.SpaceID)
	if err != nil {
		return err
	}
	if !ok {
		// Not even visible: 404 unless it is visible-but-uneditable, which
		// the handler maps from GetSpace; here a non-member is 404.
		readable, err := checker.CanReadSpace(ctx, in.SpaceID)
		if err != nil {
			return err
		}
		if readable {
			return ErrForbidden
		}
		return ErrNotFound
	}
	if in.ParentID == nil {
		return nil
	}
	parent, err := q.GetPage(ctx, pgUUID(*in.ParentID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("get parent: %w", err)
	}
	if uuidFromPG(parent.SpaceID) != in.SpaceID {
		return ErrNotFound // parents live in the page's space
	}
	parentOK, err := checker.CanEditPage(ctx, *in.ParentID)
	if err != nil {
		return err
	}
	if !parentOK {
		return ErrForbidden
	}
	return nil
}

// nextPosition computes the fracindex key for a new page: after the anchor
// when AfterID is set, otherwise after the last live sibling.
func (s *Service) nextPosition(ctx context.Context, q *db.Queries, in CreateInput) (string, error) {
	if in.AfterID != nil {
		anchor, err := q.GetPage(ctx, pgUUID(*in.AfterID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", ErrNotFound
			}
			return "", fmt.Errorf("get anchor: %w", err)
		}
		if uuidFromPG(anchor.SpaceID) != in.SpaceID || !equalPtrUUID(anchor.ParentID, nullUUIDPtr(in.ParentID)) {
			return "", ErrNotFound // anchors are siblings of the new page
		}
		next, err := q.NextSiblingPosition(ctx, db.NextSiblingPositionParams{
			SpaceID:  pgUUID(in.SpaceID),
			ParentID: nullUUIDPtr(in.ParentID),
			Position: anchor.Position,
		})
		if err != nil {
			return "", fmt.Errorf("next sibling: %w", err)
		}
		return fracindex.KeyBetween(anchor.Position, textString(next))
	}
	max, err := q.MaxSiblingPosition(ctx, db.MaxSiblingPositionParams{
		SpaceID:  pgUUID(in.SpaceID),
		ParentID: nullUUIDPtr(in.ParentID),
	})
	if err != nil {
		return "", fmt.Errorf("max sibling: %w", err)
	}
	return fracindex.KeyBetween(textString(max), "")
}

// Get loads a page the actor can read, with breadcrumbs and version.
func (s *Service) Get(ctx context.Context, actor auth.User, id uuid.UUID) (Page, error) {
	q := db.New(s.pool)
	row, err := q.GetPage(ctx, pgUUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Page{}, ErrNotFound
		}
		return Page{}, fmt.Errorf("get page: %w", err)
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	ok, err := checker.CanReadPage(ctx, id)
	if err != nil {
		return Page{}, err
	}
	if !ok {
		return Page{}, ErrNotFound
	}
	crumbs, err := q.PageBreadcrumbs(ctx, pgUUID(id))
	if err != nil {
		return Page{}, fmt.Errorf("breadcrumbs: %w", err)
	}
	breadcrumbs := make([]Breadcrumb, 0, len(crumbs))
	for _, c := range crumbs {
		breadcrumbs = append(breadcrumbs, Breadcrumb{
			ID:    uuidFromPG(c.ID),
			Title: c.Title,
			Icon:  textPtr(c.Icon),
		})
	}
	return s.fromRow(ctx, q, actor, row, breadcrumbs)
}

// Delete soft-deletes the page and its whole subtree with one timestamp.
func (s *Service) Delete(ctx context.Context, actor auth.User, id uuid.UUID) error {
	q := db.New(s.pool)
	if _, err := q.GetPage(ctx, pgUUID(id)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("get page: %w", err)
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable, err := checker.CanReadPage(ctx, id)
	if err != nil {
		return err
	}
	if !readable {
		return ErrNotFound
	}
	editable, err := checker.CanEditPage(ctx, id)
	if err != nil {
		return err
	}
	if !editable {
		return ErrForbidden
	}

	ids, err := q.PageSubtreeIDs(ctx, pgUUID(id))
	if err != nil {
		return fmt.Errorf("subtree: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tq := db.New(tx)
	if err := tq.SoftDeletePages(ctx, db.SoftDeletePagesParams{
		Column1:   ids,
		DeletedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}); err != nil {
		return fmt.Errorf("soft-delete pages: %w", err)
	}
	return tx.Commit(ctx)
}

// fromRow maps a db row plus optional breadcrumbs into a Page, parsing the
// properties column.
func (s *Service) fromRow(_ context.Context, _ *db.Queries, _ auth.User, row db.Page, breadcrumbs []Breadcrumb) (Page, error) {
	p := Page{
		ID:             uuidFromPG(row.ID),
		SpaceID:        uuidFromPG(row.SpaceID),
		ParentID:       ptrFromPG(row.ParentID),
		Title:          row.Title,
		Icon:           textPtr(row.Icon),
		Position:       row.Position,
		FrontmatterRaw: row.FrontmatterRaw,
		ContentMD:      row.ContentMd,
		Version:        int(row.Version),
		CreatedBy:      ptrFromPG(row.CreatedBy),
		UpdatedBy:      ptrFromPG(row.UpdatedBy),
		CreatedAt:      row.CreatedAt.Time,
		UpdatedAt:      row.UpdatedAt.Time,
		Breadcrumbs:    breadcrumbs,
	}
	if len(row.Properties) > 0 {
		p.Properties = map[string]any{}
		if err := json.Unmarshal(row.Properties, &p.Properties); err != nil {
			return Page{}, fmt.Errorf("parse properties: %w", err)
		}
	}
	return p, nil
}

// marshalProperties parses front-matter into the properties JSON; invalid
// YAML is ErrFrontmatterInvalid. An empty file yields the empty object.
func marshalProperties(frontmatterRaw string) ([]byte, error) {
	props := map[string]any{}
	if frontmatterRaw != "" {
		parsed, err := frontmatter.Parse(frontmatterRaw)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrFrontmatterInvalid, err)
		}
		props = parsed
	}
	b, err := json.Marshal(props)
	if err != nil {
		return nil, fmt.Errorf("marshal properties: %w", err)
	}
	return b, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func textParam(s string) pgtype.Text {
	if s == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: s, Valid: true}
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

// textString maps a nullable text column (interface{}) to a plain string;
// NULL is the empty string, which fracindex reads as "no bound".
func textString(v any) string {
	s, _ := v.(string)
	return s
}

func nullUUIDPtr(id *uuid.UUID) pgtype.UUID {
	if id == nil {
		return pgtype.UUID{}
	}
	return pgtype.UUID{Bytes: *id, Valid: true}
}

func ptrFromPG(u pgtype.UUID) *uuid.UUID {
	if !u.Valid {
		return nil
	}
	id := uuid.UUID(u.Bytes)
	return &id
}

func equalPtrUUID(a, b pgtype.UUID) bool {
	if !a.Valid && !b.Valid {
		return true
	}
	return a.Valid && b.Valid && a.Bytes == b.Bytes
}

func pgUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func uuidFromPG(u pgtype.UUID) uuid.UUID {
	if !u.Valid {
		return uuid.Nil
	}
	return uuid.UUID(u.Bytes)
}
