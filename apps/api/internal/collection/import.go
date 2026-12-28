// import.go — the Thicket ZIP import restore path (MD§6, MD§7). An imported
// collection page carries its schema and views in the archive's thicket:
// block; the importer assigns every view id up front so the thicket-view
// blocks of the archive can be remapped before the insert.

package collection

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// ImportedView is one view of an imported collection: the importer assigned
// the id.
type ImportedView struct {
	ID         uuid.UUID
	Name       string
	Type       string
	Definition json.RawMessage
}

// RestoreImportedInTx restores one imported collection page on exec: it
// flips is_collection, inserts the exported schema and the views with the
// ids the importer assigned, in export order. No authz runs here — the
// import authorized the space once, up front, and the page is on exec.
func (s *Service) RestoreImportedInTx(ctx context.Context, exec db.DBTX, actor auth.User, pageID uuid.UUID, schema json.RawMessage, views []ImportedView) error {
	q := db.New(exec)
	if err := q.SetPageIsCollection(ctx, db.SetPageIsCollectionParams{
		ID:           pgutil.UUID(pageID),
		IsCollection: pgtype.Bool{Bool: true, Valid: true},
		UpdatedBy:    pgutil.UUID(actor.ID),
	}); err != nil {
		return fmt.Errorf("mark collection page: %w", err)
	}
	if _, err := q.CreateCollectionSchema(ctx, db.CreateCollectionSchemaParams{
		PageID:    pgutil.UUID(pageID),
		Schema:    schema,
		CreatedBy: pgutil.UUID(actor.ID),
		UpdatedBy: pgutil.UUID(actor.ID),
	}); err != nil {
		return fmt.Errorf("import collection schema: %w", err)
	}
	for _, v := range views {
		position, err := nextViewPosition(ctx, q, pageID)
		if err != nil {
			return err
		}
		if _, err := q.CreateCollectionViewImported(ctx, db.CreateCollectionViewImportedParams{
			ID:               pgutil.UUID(v.ID),
			CollectionPageID: pgutil.UUID(pageID),
			Name:             v.Name,
			ViewTypeKey:      ref.ViewType(v.Type),
			Position:         position,
			Definition:       v.Definition,
			CreatedBy:        pgutil.UUID(actor.ID),
			UpdatedBy:        pgutil.UUID(actor.ID),
		}); err != nil {
			return fmt.Errorf("import view %q: %w", v.Name, err)
		}
	}
	return nil
}
