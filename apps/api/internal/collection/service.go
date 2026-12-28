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
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/fracindex"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/page"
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

// Service owns collection schemas and views. maxUploadBytes caps CSV
// imports at the configured upload size (COL§7, specs/api.md §2.5); dataDir
// is where the import endpoints stage uploaded files for their jobs.
type Service struct {
	pool           *pgxpool.Pool
	pages          *page.Service
	maxUploadBytes int64
	dataDir        string
}

// New builds the collection service. pages creates the child pages that
// collection rows are; maxUploadBytes caps the CSV import upload; dataDir is
// the data directory (its imports/ subfolder stages upload files).
func New(pool *pgxpool.Pool, pages *page.Service, maxUploadBytes int64, dataDir string) *Service {
	return &Service{pool: pool, pages: pages, maxUploadBytes: maxUploadBytes, dataDir: dataDir}
}

// MaxUploadBytes reports the CSV import size cap.
func (s *Service) MaxUploadBytes() int64 { return s.maxUploadBytes }

// importsDir is the staging folder for uploaded CSV files, under the data
// directory (specs/api.md §2.11 keeps /data subfolders per feature).
func (s *Service) importsDir() string { return filepath.Join(s.dataDir, "imports") }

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

// OptionRename is one entry of a PUT schema's optionRenames (COL§2.3): a
// rename cannot be told apart from a removal plus an addition, so the client
// says which option changed its name.
type OptionRename struct {
	Key  string `json:"key"`
	From string `json:"from"`
	To   string `json:"to"`
}

// PutInput is a PUT schema request body.
type PutInput struct {
	Schema        Schema
	OptionRenames []OptionRename
}

// PutSchema validates and stores a replacement schema under If-Match, and
// records who changed it (Q-030). A changed property type enqueues
// COLLECTION_RETYPE and a property with option renames enqueues
// COLLECTION_OPTION_RENAME; renames also rewrite the saved views that use
// the old value, in the same transaction (COL§2.2–§2.3). It returns the new
// schema, its new version and the enqueued job ids.
func (s *Service) PutSchema(ctx context.Context, actor auth.User, pageID uuid.UUID, ifMatch *int, in PutInput) (Schema, int, []uuid.UUID, error) {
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
	doc := in.Schema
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
	old, err := ParseSchema(row.Schema)
	if err != nil {
		return Schema{}, 0, nil, fmt.Errorf("stored schema is invalid: %w", err)
	}
	if err := checkImmutable(old, doc); err != nil {
		return Schema{}, 0, nil, err
	}
	if err := validateRenames(old, doc, in.OptionRenames); err != nil {
		return Schema{}, 0, nil, err
	}
	stored, err := Encode(doc)
	if err != nil {
		return Schema{}, 0, nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Schema{}, 0, nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tq := db.New(tx)

	n, err := tq.UpdateCollectionSchema(ctx, db.UpdateCollectionSchemaParams{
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

	jobIDs := []uuid.UUID{}
	// Removed and retyped columns reach the saved views in this transaction:
	// dead filter conditions, sort keys and groupBy go.
	if err := pruneViewsForSchema(ctx, tq, actor, pageID, old, doc); err != nil {
		return Schema{}, 0, nil, err
	}
	// Type changes enqueue one COLLECTION_RETYPE per changed property
	// (COL§2.2).
	for _, changed := range changedTypes(old, doc) {
		id, err := job.EnqueueAs(ctx, tx, ref.JobKindCollectionRetype, rowJobPayload{
			CollectionID: pageID.String(),
			Key:          changed.Key,
			From:         string(changed.From),
			To:           string(changed.To),
			UserID:       actor.ID.String(),
		}, time.Time{}, &actor.ID)
		if err != nil {
			return Schema{}, 0, nil, err
		}
		jobIDs = append(jobIDs, pgutil.FromUUID(id.ID))
	}
	// Option renames rewrite the saved views in this transaction, then one job
	// per property updates the rows. Both take every value from its original,
	// so a swap keeps both sides (COL§2.3).
	if len(in.OptionRenames) > 0 {
		if err := applyOptionRenamesToViews(ctx, tq, actor, pageID, in.OptionRenames); err != nil {
			return Schema{}, 0, nil, err
		}
	}
	for _, prop := range doc.Properties {
		renames := []OptionRename{}
		for _, r := range in.OptionRenames {
			if r.Key == prop.Key {
				renames = append(renames, r)
			}
		}
		if len(renames) == 0 {
			continue
		}
		id, err := job.EnqueueAs(ctx, tx, ref.JobKindCollectionOptionRename, rowJobPayload{
			CollectionID: pageID.String(),
			Key:          prop.Key,
			Renames:      renames,
			UserID:       actor.ID.String(),
		}, time.Time{}, &actor.ID)
		if err != nil {
			return Schema{}, 0, nil, err
		}
		jobIDs = append(jobIDs, pgutil.FromUUID(id.ID))
	}

	if err := tx.Commit(ctx); err != nil {
		return Schema{}, 0, nil, fmt.Errorf("commit: %w", err)
	}
	return doc, *ifMatch + 1, jobIDs, nil
}

// changedTypes lists the properties whose type differs between two schemas,
// matched by key: only keys present in both carry values to convert.
type typeChange struct {
	Key  string
	From ref.PropertyType
	To   ref.PropertyType
}

func changedTypes(old, next Schema) []typeChange {
	oldTypes := map[string]ref.PropertyType{}
	for _, p := range old.Properties {
		oldTypes[p.Key] = p.Type
	}
	var changes []typeChange
	for _, p := range next.Properties {
		if from, ok := oldTypes[p.Key]; ok && from != p.Type {
			changes = append(changes, typeChange{Key: p.Key, From: from, To: p.Type})
		}
	}
	return changes
}

// validateRenames checks each rename against the old and the new schema:
// the property exists in both, the old value is an option of the old
// property and the new value an option of the new one (COL§2.3).
func validateRenames(old, next Schema, renames []OptionRename) error {
	fields := validation.Errors{}
	oldProps := propsByKey(old)
	newProps := propsByKey(next)
	for i, r := range renames {
		at := fmt.Sprintf("optionRenames[%d]", i)
		oldProp, hadOld := oldProps[r.Key]
		newProp, hasNew := newProps[r.Key]
		if !hadOld || !hasNew {
			fields[at+".key"] = "must name a property that exists before and after"
			continue
		}
		if r.From == r.To {
			fields[at] = "from and to must differ"
			continue
		}
		if !hasOption(oldProp, r.From) {
			fields[at+".from"] = "must be an option of the old property"
		}
		if !hasOption(newProp, r.To) {
			fields[at+".to"] = "must be an option of the new property"
		}
	}
	return fields.Err()
}

func propsByKey(s Schema) map[string]Property {
	out := map[string]Property{}
	for _, p := range s.Properties {
		out[p.Key] = p
	}
	return out
}

func hasOption(p Property, value string) bool {
	for _, o := range p.Options {
		if o.Value == value {
			return true
		}
	}
	return false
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

// loadParsedSchema loads the live schema document and parses it (COL§2).
func (s *Service) loadParsedSchema(ctx context.Context, q *db.Queries, actor auth.User, pageID uuid.UUID) (Schema, error) {
	row, err := s.loadSchema(ctx, q, actor, pageID)
	if err != nil {
		return Schema{}, err
	}
	doc, err := ParseSchema(row.Schema)
	if err != nil {
		return Schema{}, fmt.Errorf("stored schema is invalid: %w", err)
	}
	return doc, nil
}

// nextViewPosition appends after the last live view (COL§3: new views are
// placed last).
func nextViewPosition(ctx context.Context, q *db.Queries, pageID uuid.UUID) (string, error) {
	last, err := q.MaxLiveCollectionViewPosition(ctx, pgutil.UUID(pageID))
	if err != nil {
		return "", fmt.Errorf("max view position: %w", err)
	}
	pos, err := fracindex.KeyBetween(last, "")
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
