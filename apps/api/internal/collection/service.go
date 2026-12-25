// Package collection implements collections: pages with is_collection =
// true whose rows are their child pages, with property values in the rows'
// front-matter (specs/collections.md §1–§3; specs/api.md §2.9). The query
// compiler in query.go is the only place SQL is built dynamically (§4).
package collection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/fracindex"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// Domain errors, mapped to HTTP statuses by the handlers.
var (
	// ErrNotFound covers "does not exist" and "exists but is not visible":
	// inaccessible resources are 404, not 403 (specs/api.md §1.6).
	ErrNotFound = errors.New("collection not found")
	// ErrForbidden is for visible resources the caller may not change (403).
	ErrForbidden = errors.New("not allowed")
	// ErrNotCollection is DELETE/GET/PUT on a page that is not a collection.
	ErrNotCollection = errors.New("page is not a collection")
	// ErrAlreadyCollection is the convert of a page that already is one
	// (409 CONFLICT, specs/api.md §2.9).
	ErrAlreadyCollection = errors.New("page is already a collection")
	// ErrVersionConflict is the stale If-Match on versioned writes: 409
	// VERSION_CONFLICT (specs/api.md §1.4).
	ErrVersionConflict = errors.New("version conflict")
	// ErrVersionMissing is the write without If-Match: 428
	// PRECONDITION_REQUIRED (specs/api.md §1.4).
	ErrVersionMissing = errors.New("If-Match required")
)

// View is a saved view as services and handlers see it (COL§3).
type View struct {
	ID         uuid.UUID
	Name       string
	Type       ref.ViewType
	Definition json.RawMessage
	Version    int
}

// VersionConflictError is the 409 of a stale If-Match; Current is the stored
// version, reported as details.currentVersion (specs/api.md#errors).
type VersionConflictError struct {
	Current int
}

func (e *VersionConflictError) Error() string { return ErrVersionConflict.Error() }

// Unwrap keeps errors.Is(err, ErrVersionConflict) working.
func (e *VersionConflictError) Unwrap() error { return ErrVersionConflict }

// defaultViewName is the view a fresh collection starts with (api.md §2.9).
const defaultViewName = "All"

// Service owns collection schemas and views.
type Service struct {
	pool *pgxpool.Pool
}

// New builds the collection service.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Convert turns a page into a collection: is_collection = true, one empty
// schema and one default TABLE view "All", all in one transaction (COL§1).
// Existing children simply become rows; nothing about them changes.
func (s *Service) Convert(ctx context.Context, actor auth.User, pageID uuid.UUID) (Schema, []View, error) {
	q := db.New(s.pool)
	page, err := s.loadWritable(ctx, q, actor, pageID)
	if err != nil {
		return Schema{}, nil, err
	}
	if page.IsCollection.Bool {
		return Schema{}, nil, ErrAlreadyCollection
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Schema{}, nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tq := db.New(tx)

	if err := tq.SetPageIsCollection(ctx, db.SetPageIsCollectionParams{
		ID:           pgutil.UUID(pageID),
		IsCollection: pgtype.Bool{Bool: true, Valid: true},
		UpdatedBy:    pgutil.UUID(actor.ID),
	}); err != nil {
		return Schema{}, nil, fmt.Errorf("set is_collection: %w", err)
	}
	empty, err := Encode(Schema{Properties: []Property{}})
	if err != nil {
		return Schema{}, nil, err
	}
	schemaRow, err := tq.CreateCollectionSchema(ctx, db.CreateCollectionSchemaParams{
		PageID:    pgutil.UUID(pageID),
		Schema:    empty,
		CreatedBy: pgutil.UUID(actor.ID),
		UpdatedBy: pgutil.UUID(actor.ID),
	})
	if err != nil {
		return Schema{}, nil, fmt.Errorf("create schema: %w", err)
	}
	doc, err := ParseSchema(schemaRow.Schema)
	if err != nil {
		return Schema{}, nil, err
	}
	views, err := createDefaultView(ctx, tq, actor, pageID)
	if err != nil {
		return Schema{}, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Schema{}, nil, fmt.Errorf("commit: %w", err)
	}
	return doc, views, nil
}

// createDefaultView appends the TABLE view "All" with an empty definition.
func createDefaultView(ctx context.Context, tq *db.Queries, actor auth.User, pageID uuid.UUID) ([]View, error) {
	position, err := nextViewPosition(ctx, tq, pageID)
	if err != nil {
		return nil, err
	}
	row, err := tq.CreateCollectionView(ctx, db.CreateCollectionViewParams{
		CollectionPageID: pgutil.UUID(pageID),
		Name:             defaultViewName,
		ViewTypeKey:      ref.ViewTypeTable,
		Position:         position,
		Definition:       []byte(`{}`),
		CreatedBy:        pgutil.UUID(actor.ID),
		UpdatedBy:        pgutil.UUID(actor.ID),
	})
	if err != nil {
		return nil, fmt.Errorf("create default view: %w", err)
	}
	return []View{fromViewRow(row)}, nil
}

// TurnBack soft-deletes the schema and views and clears is_collection
// (COL§1). Rows become ordinary subpages; their front-matter is untouched.
func (s *Service) TurnBack(ctx context.Context, actor auth.User, pageID uuid.UUID) error {
	q := db.New(s.pool)
	page, err := s.loadWritable(ctx, q, actor, pageID)
	if err != nil {
		return err
	}
	if !page.IsCollection.Bool {
		return ErrNotCollection
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tq := db.New(tx)

	if _, err := tq.SoftDeleteCollectionSchemaByPage(ctx, db.SoftDeleteCollectionSchemaByPageParams{
		PageID:    pgutil.UUID(pageID),
		UpdatedBy: pgutil.UUID(actor.ID),
	}); err != nil {
		return fmt.Errorf("soft-delete schema: %w", err)
	}
	if _, err := tq.SoftDeleteCollectionViewsByPage(ctx, db.SoftDeleteCollectionViewsByPageParams{
		CollectionPageID: pgutil.UUID(pageID),
		UpdatedBy:        pgutil.UUID(actor.ID),
	}); err != nil {
		return fmt.Errorf("soft-delete views: %w", err)
	}
	if err := tq.SetPageIsCollection(ctx, db.SetPageIsCollectionParams{
		ID:           pgutil.UUID(pageID),
		IsCollection: pgtype.Bool{Bool: false, Valid: true},
		UpdatedBy:    pgutil.UUID(actor.ID),
	}); err != nil {
		return fmt.Errorf("clear is_collection: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// GetSchema returns the live schema document and its version for the ETag.
func (s *Service) GetSchema(ctx context.Context, actor auth.User, pageID uuid.UUID) (Schema, int, error) {
	q := db.New(s.pool)
	row, err := s.loadSchema(ctx, q, actor, pageID)
	if err != nil {
		return Schema{}, 0, err
	}
	doc, err := ParseSchema(row.Schema)
	if err != nil {
		return Schema{}, 0, fmt.Errorf("stored schema is invalid: %w", err)
	}
	return doc, int(row.Version), nil
}

// PutSchema validates and stores a replacement schema under If-Match, and
// records who changed it (Q-030). Type changes and option renames enqueue
// jobs; that arrives with M5-T02b and jobIds stays empty until then.
func (s *Service) PutSchema(ctx context.Context, actor auth.User, pageID uuid.UUID, ifMatch *int, doc Schema) (Schema, int, []uuid.UUID, error) {
	q := db.New(s.pool)
	page, err := s.loadWritable(ctx, q, actor, pageID)
	if err != nil {
		return Schema{}, 0, nil, err
	}
	if !page.IsCollection.Bool {
		return Schema{}, 0, nil, ErrNotFound
	}
	if ifMatch == nil {
		return Schema{}, 0, nil, ErrVersionMissing
	}
	if err := Validate(&doc); err != nil {
		return Schema{}, 0, nil, err
	}
	row, err := q.GetLiveCollectionSchemaByPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Schema{}, 0, nil, ErrNotFound
		}
		return Schema{}, 0, nil, fmt.Errorf("get schema: %w", err)
	}
	// COL§2: the tags property's type cannot change.
	old, err := ParseSchema(row.Schema)
	if err != nil {
		return Schema{}, 0, nil, fmt.Errorf("stored schema is invalid: %w", err)
	}
	if err := checkImmutable(old, doc); err != nil {
		return Schema{}, 0, nil, err
	}
	stored, err := Encode(doc)
	if err != nil {
		return Schema{}, 0, nil, err
	}
	n, err := q.UpdateCollectionSchema(ctx, db.UpdateCollectionSchemaParams{
		PageID:    pgutil.UUID(pageID),
		Schema:    stored,
		UpdatedBy: pgutil.UUID(actor.ID),
		Version:   int32(*ifMatch),
	})
	if err != nil {
		return Schema{}, 0, nil, fmt.Errorf("update schema: %w", err)
	}
	if n == 0 {
		return Schema{}, 0, nil, &VersionConflictError{Current: int(row.Version)}
	}
	return doc, *ifMatch + 1, nil, nil
}

// checkImmutable enforces the rules a schema replacement may not break
// (COL§2): the tags property keeps its MULTI_SELECT type. Key immutability
// needs no check here: dropping and re-adding a key is a removal plus an
// addition, and front-matter is never touched (COL§2).
func checkImmutable(old, next Schema) error {
	oldTypes := map[string]ref.PropertyType{}
	for _, p := range old.Properties {
		oldTypes[p.Key] = p.Type
	}
	for _, p := range next.Properties {
		if p.Key == "tags" && oldTypes["tags"] != "" && oldTypes["tags"] != p.Type {
			return validation.Errors{
				"schema.properties": "the tags property's type cannot change",
			}
		}
	}
	return nil
}

// loadWritable resolves the page and requires edit access; a page that is
// not visible at all is ErrNotFound (specs/api.md §1.6).
func (s *Service) loadWritable(ctx context.Context, q *db.Queries, actor auth.User, pageID uuid.UUID) (db.Page, error) {
	page, err := q.GetCollectionPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Page{}, ErrNotFound
		}
		return db.Page{}, fmt.Errorf("get page: %w", err)
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	ok, err := checker.CanEditPage(ctx, pageID)
	if err != nil {
		return db.Page{}, err
	}
	if !ok {
		readable, err := checker.CanReadPage(ctx, pageID)
		if err != nil {
			return db.Page{}, err
		}
		if !readable {
			return db.Page{}, ErrNotFound
		}
		return db.Page{}, ErrForbidden
	}
	return page, nil
}

// loadSchema resolves a live collection the caller may read, with its live
// schema row. A non-collection answers ErrNotFound: there is no collection
// here to reveal.
func (s *Service) loadSchema(ctx context.Context, q *db.Queries, actor auth.User, pageID uuid.UUID) (db.CollectionSchema, error) {
	page, err := q.GetCollectionPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.CollectionSchema{}, ErrNotFound
		}
		return db.CollectionSchema{}, fmt.Errorf("get page: %w", err)
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable, err := checker.CanReadPage(ctx, pageID)
	if err != nil {
		return db.CollectionSchema{}, err
	}
	if !readable {
		return db.CollectionSchema{}, ErrNotFound
	}
	if !page.IsCollection.Bool {
		return db.CollectionSchema{}, ErrNotFound
	}
	row, err := q.GetLiveCollectionSchemaByPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.CollectionSchema{}, ErrNotFound
		}
		return db.CollectionSchema{}, fmt.Errorf("get schema: %w", err)
	}
	return row, nil
}

// nextViewPosition appends after the last live view (COL§3: new views are
// placed last).
func nextViewPosition(ctx context.Context, q *db.Queries, pageID uuid.UUID) (string, error) {
	last, err := q.MaxLiveCollectionViewPosition(ctx, pgutil.UUID(pageID))
	if err != nil {
		return "", fmt.Errorf("max view position: %w", err)
	}
	pos, err := fracindex.KeyBetween("", last)
	if err != nil {
		return "", fmt.Errorf("view position: %w", err)
	}
	return pos, nil
}

// fromViewRow maps a database row to the service View.
func fromViewRow(row db.CollectionView) View {
	return View{
		ID:         pgutil.FromUUID(row.ID),
		Name:       row.Name,
		Type:       row.ViewTypeKey,
		Definition: json.RawMessage(row.Definition),
		Version:    int(row.Version),
	}
}
