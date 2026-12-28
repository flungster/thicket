// import.go — the Thicket ZIP import create path (MD§7). An import inserts
// pages with the ids and timestamps the archive carries: the importer
// assigns every new UUID up front so [[…|uuid]] links can be rewritten
// before the insert, and createdAt/updatedAt are restored instead of
// defaulting to now(). Link and tag reconciliation is deferred: it runs once
// after the whole archive exists (ReconcileImportedInTx), so links resolve
// against pages that come later in the archive too.

package page

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// CreateImportedInput is one imported page.
type CreateImportedInput struct {
	ID             uuid.UUID // assigned by the importer, not the database
	SpaceID        uuid.UUID
	ParentID       *uuid.UUID
	Title          string
	Icon           string
	FrontmatterRaw string
	ContentMD      string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (in CreateImportedInput) validate() error {
	fields := validation.Errors{}
	fields.Length("title", in.Title, 0, maxTitle)
	fields.Length("icon", in.Icon, 0, maxIcon)
	return fields.Err()
}

// CreateImportedInTx inserts one imported page on exec, under the same
// authz as CreateInTx and appended after the existing siblings so the
// importer's creation order restores the archive's order (MD§7). It records
// no links: the import reconciles the whole archive once every page exists
// (ReconcileImportedInTx); the search job is enqueued on exec like any create.
func (s *Service) CreateImportedInTx(ctx context.Context, exec db.DBTX, actor auth.User, in CreateImportedInput) (db.Page, error) {
	if err := in.validate(); err != nil {
		return db.Page{}, err
	}
	q := db.New(exec)
	base := CreateInput{SpaceID: in.SpaceID, ParentID: in.ParentID, Title: in.Title, Icon: in.Icon}
	if err := s.checkCreate(ctx, q, actor, base); err != nil {
		return db.Page{}, err
	}
	_, properties, err := marshalProperties(in.FrontmatterRaw)
	if err != nil {
		return db.Page{}, err
	}
	position, err := s.nextPosition(ctx, q, base)
	if err != nil {
		return db.Page{}, fmt.Errorf("create imported page: %w", err)
	}
	row, err := q.CreatePageImported(ctx, db.CreatePageImportedParams{
		ID:             pgutil.UUID(in.ID),
		SpaceID:        pgutil.UUID(in.SpaceID),
		ParentID:       nullUUIDPtr(in.ParentID),
		Position:       position,
		Title:          in.Title,
		Icon:           pgutil.Text(in.Icon),
		FrontmatterRaw: in.FrontmatterRaw,
		Properties:     properties,
		ContentMd:      in.ContentMD,
		CreatedAt:      pgtype.Timestamptz{Time: in.CreatedAt.UTC(), Valid: true},
		UpdatedAt:      pgtype.Timestamptz{Time: in.UpdatedAt.UTC(), Valid: true},
		CreatedBy:      pgutil.UUID(actor.ID),
		UpdatedBy:      pgutil.UUID(actor.ID),
	})
	if err != nil {
		return db.Page{}, err
	}
	// Enqueued on exec, so the search job commits with the page (architecture.md §8 rule 4).
	if _, err := job.Enqueue(ctx, exec, ref.JobKindSearchIndex, searchDoc{PageID: in.ID.String()}, time.Time{}); err != nil {
		return db.Page{}, err
	}
	return row, nil
}

// ReconcileImportedInTx re-derives one imported page's links and tags on
// exec. The ZIP importer calls it after every page is inserted, so link and
// embed targets that carry archive ids point at the imported pages (MD§7).
func (s *Service) ReconcileImportedInTx(ctx context.Context, exec db.DBTX, actor auth.User, pageID, spaceID uuid.UUID, contentMD, frontmatterRaw string) error {
	parsedProps, _, err := marshalProperties(frontmatterRaw)
	if err != nil {
		return err
	}
	return s.reconcileLinks(ctx, db.New(exec), actor, pageID, spaceID, contentMD, parsedProps)
}
