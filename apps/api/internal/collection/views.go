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

// CreateView appends a view last (COL§3) and validates its definition: first
// structurally, then against the current schema — unknown properties or
// operators are rejected with 400 (COL§3, COL§4 rule 1).
func (s *Service) CreateView(ctx context.Context, actor auth.User, pageID uuid.UUID, in CreateViewInput) (View, error) {
	q := db.New(s.pool)
	page, err := s.loadWritable(ctx, q, actor, pageID)
	if err != nil {
		return View{}, err
	}
	if !page.IsCollection.Bool {
		return View{}, ErrNotFound
	}
	definition, def, err := normalizeViewInput(in.Name, in.Type, in.Definition)
	if err != nil {
		return View{}, err
	}
	schema, err := s.loadParsedSchema(ctx, q, actor, pageID)
	if err != nil {
		return View{}, err
	}
	if err := checkDefinitionCompiles(schema, def); err != nil {
		return View{}, validation.Errors{"definition": err.Error()}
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
		var def ViewDefinition
		definition, def, err = normalizeViewInput(name, row.ViewTypeKey, in.Definition)
		if err != nil {
			return View{}, err
		}
		schema, err := s.loadParsedSchema(ctx, q, actor, pgutil.FromUUID(row.CollectionPageID))
		if err != nil {
			return View{}, err
		}
		if err := checkDefinitionCompiles(schema, def); err != nil { // R6-F31.
			return View{}, validation.Errors{"definition": err.Error()}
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
	row, err := q.GetLiveCollectionView(ctx, pgutil.UUID(viewID)) // find the collection...
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("get view: %w", err)
	}
	if _, err := s.loadWritable(ctx, q, actor, pgutil.FromUUID(row.CollectionPageID)); err != nil {
		return err // ... and check the write right outside the transaction.
	}

	tx, err := s.pool.Begin(ctx) // one transaction for check and delete (R6-F49)...
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tq := db.New(tx)

	// Lock the collection's live views, in position order so concurrent deletes
	// serialize; count under lock.
	live, err := tq.ListLiveCollectionViewsForUpdate(ctx, row.CollectionPageID)
	if err != nil {
		return fmt.Errorf("list views: %w", err)
	}

	stillLive := false // the view may have been deleted between read and lock...
	for i := range live {
		if pgutil.FromUUID(live[i].ID) == viewID {
			stillLive = true
		}
	}
	if !stillLive {
		return ErrNotFound // ... in which case it is gone.
	}
	if len(live) <= 1 { // otherwise the last view stays (COL§1).
		return ErrLastView
	}

	if _, err := tq.SoftDeleteCollectionView(ctx, db.SoftDeleteCollectionViewParams{
		ID:        pgutil.UUID(viewID),
		UpdatedBy: pgutil.UUID(actor.ID),
	}); err != nil {
		return fmt.Errorf("delete view: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// normalizeViewInput validates the name and parses/validates the definition
// structurally (COL§3); an empty body becomes `{}`. The parsed view is
// returned so the caller can compile it against the schema (R6-F31).
func normalizeViewInput(name string, viewType ref.ViewType, definition json.RawMessage) (json.RawMessage, ViewDefinition, error) {
	if err := validateViewName(name); err != nil {
		return nil, ViewDefinition{}, err
	}
	if len(definition) == 0 {
		def, err := ParseViewDefinition([]byte(`{}`), viewType) // BOARD rejects an empty config.
		if err != nil {
			return json.RawMessage(`{}`), ViewDefinition{}, validation.Errors{"definition": err.Error()}
		}
		return json.RawMessage(`{}`), def, nil
	}
	def, err := ParseViewDefinition(definition, viewType)
	if err != nil {
		return nil, ViewDefinition{}, validation.Errors{"definition": err.Error()}
	}
	return definition, def, nil
}

// checkDefinitionCompiles runs the query compiler over a saved view: every
// filter property and operator, sort key and groupBy must fit the current
// schema (COL§4 rule 1). The built SQL is never executed; it only proves the
// definition can be queried.
func checkDefinitionCompiles(schema Schema, def ViewDefinition) error {
	opts := QueryOpts{ParentID: pgutil.UUID(uuid.New())} // a bind placeholder only.
	if _, err := BuildRowsQuery(def, schema, opts); err != nil {
		return err
	}
	if def.GroupBy != nil { // grouping is compiled by its own builder.
		if _, err := BuildGroupTotalsQuery(def, schema, opts); err != nil {
			return err // R6-F31: reject properties that cannot group.
		}
	}
	return nil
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
