// Saved views CRUD (specs/api.md §2.9, specs/collections.md §3): the view
// list, creation (type fixed at creation, new views last), a versioned
// update under If-Match and a delete that cannot take the last view away.
// Writes record who made them (Q-030).

package collection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// ErrLastView is the delete of a collection's only live view: a collection
// always has ≥ 1 view (COL§1), so the answer is 409 CONFLICT.
var ErrLastView = errors.New("last view of the collection")

// CreateViewInput is a POST /collections/{pageId}/views body.
type CreateViewInput struct {
	Name       string
	Type       ref.ViewType
	Definition json.RawMessage // nil or {} for a fresh view
}

// UpdateViewInput is a PUT /views/{viewId} body: nil fields keep their
// stored value; the type never changes (COL§3).
type UpdateViewInput struct {
	Name       *string
	Definition json.RawMessage // nil keeps the stored definition
}

// ListViews returns the collection's live views in tab order.
func (s *Service) ListViews(ctx context.Context, actor auth.User, pageID uuid.UUID) ([]View, error) {
	q := db.New(s.pool)
	if _, err := s.loadSchema(ctx, q, actor, pageID); err != nil {
		return nil, err
	}
	rows, err := q.ListLiveCollectionViews(ctx, pgutil.UUID(pageID))
	if err != nil {
		return nil, fmt.Errorf("list views: %w", err)
	}
	views := make([]View, 0, len(rows))
	for _, row := range rows {
		views = append(views, fromViewRow(row))
	}
	return views, nil
}

// CreateView appends a view last (COL§3) and validates its definition
// structurally; unknown property keys are the query compiler's business
// (COL§4 rule 1), not the save's.
func (s *Service) CreateView(ctx context.Context, actor auth.User, pageID uuid.UUID, in CreateViewInput) (View, error) {
	q := db.New(s.pool)
	page, err := s.loadWritable(ctx, q, actor, pageID)
	if err != nil {
		return View{}, err
	}
	if !page.IsCollection.Bool {
		return View{}, ErrNotFound
	}
	definition, err := normalizeViewInput(in.Name, in.Type, in.Definition)
	if err != nil {
		return View{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return View{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tq := db.New(tx)

	position, err := nextViewPosition(ctx, tq, pageID)
	if err != nil {
		return View{}, err
	}
	row, err := tq.CreateCollectionView(ctx, db.CreateCollectionViewParams{
		CollectionPageID: pgutil.UUID(pageID),
		Name:             in.Name,
		ViewTypeKey:      in.Type,
		Position:         position,
		Definition:       definition,
		CreatedBy:        pgutil.UUID(actor.ID),
		UpdatedBy:        pgutil.UUID(actor.ID),
	})
	if err != nil {
		return View{}, fmt.Errorf("create view: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return View{}, fmt.Errorf("commit: %w", err)
	}
	return fromViewRow(row), nil
}

// UpdateView replaces the name and/or definition under If-Match, bumping the
// version; a stale version is a VersionConflictError (specs/api.md §1.4).
func (s *Service) UpdateView(ctx context.Context, actor auth.User, viewID uuid.UUID, ifMatch *int, in UpdateViewInput) (View, error) {
	q := db.New(s.pool)
	row, err := q.GetLiveCollectionView(ctx, pgutil.UUID(viewID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return View{}, ErrNotFound
		}
		return View{}, fmt.Errorf("get view: %w", err)
	}
	if _, err := s.loadWritable(ctx, q, actor, pgutil.FromUUID(row.CollectionPageID)); err != nil {
		return View{}, err
	}
	if ifMatch == nil {
		return View{}, ErrVersionMissing
	}
	name := row.Name
	if in.Name != nil {
		name = *in.Name
	}
	definition := json.RawMessage(row.Definition)
	if in.Definition != nil {
		definition, err = normalizeViewInput(name, row.ViewTypeKey, in.Definition)
		if err != nil {
			return View{}, err
		}
	}
	if err := validateViewName(name); err != nil {
		return View{}, err
	}

	n, err := q.UpdateCollectionView(ctx, db.UpdateCollectionViewParams{
		ID:         pgutil.UUID(viewID),
		Name:       name,
		Definition: definition,
		UpdatedBy:  pgutil.UUID(actor.ID),
		Version:    int32(*ifMatch),
	})
	if err != nil {
		return View{}, fmt.Errorf("update view: %w", err)
	}
	if n == 0 {
		return View{}, &VersionConflictError{Current: int(row.Version)}
	}
	updated, err := q.GetLiveCollectionView(ctx, pgutil.UUID(viewID))
	if err != nil {
		return View{}, fmt.Errorf("get updated view: %w", err)
	}
	return fromViewRow(updated), nil
}

// DeleteView soft-deletes one view. The last live view of a collection
// cannot go: the answer is ErrLastView (COL§1).
func (s *Service) DeleteView(ctx context.Context, actor auth.User, viewID uuid.UUID) error {
	q := db.New(s.pool)
	row, err := q.GetLiveCollectionView(ctx, pgutil.UUID(viewID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("get view: %w", err)
	}
	if _, err := s.loadWritable(ctx, q, actor, pgutil.FromUUID(row.CollectionPageID)); err != nil {
		return err
	}
	live, err := q.ListLiveCollectionViews(ctx, row.CollectionPageID)
	if err != nil {
		return fmt.Errorf("list views: %w", err)
	}
	if len(live) <= 1 {
		return ErrLastView
	}
	if _, err := q.SoftDeleteCollectionView(ctx, db.SoftDeleteCollectionViewParams{
		ID:        pgutil.UUID(viewID),
		UpdatedBy: pgutil.UUID(actor.ID),
	}); err != nil {
		return fmt.Errorf("delete view: %w", err)
	}
	return nil
}

// normalizeViewInput validates the name and the definition, returning the
// definition to store ({} for an absent one).
func normalizeViewInput(name string, viewType ref.ViewType, definition json.RawMessage) (json.RawMessage, error) {
	if err := validateViewName(name); err != nil {
		return nil, err
	}
	if len(definition) == 0 {
		return json.RawMessage(`{}`), nil
	}
	if _, err := ParseViewDefinition(definition, viewType); err != nil {
		return nil, validation.Errors{"definition": err.Error()}
	}
	return definition, nil
}

// validateViewName enforces the non-empty, ≤ 100 character view name
// (specs/api.md §2.9; AGENTS.md §6 limits).
func validateViewName(name string) error {
	if name == "" {
		return validation.Errors{"name": "is required"}
	}
	if len([]rune(name)) > 100 {
		return validation.Errors{"name": "must be at most 100 characters"}
	}
	return nil
}
