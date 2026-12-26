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

	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/validation"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/fracindex"
	"github.com/flungster/thicket/apps/api/internal/frontmatter"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/presence"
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
	// VERSION_CONFLICT (specs/api.md §1.4). Wraps *VersionConflictError
	// carrying the stored version for the response details.
	ErrVersionConflict = errors.New("version conflict")
	// ErrFrontmatterInvalid is the 400 case of the save pipeline: the
	// front-matter is not parseable YAML.
	ErrFrontmatterInvalid = errors.New("invalid front-matter")
	// ErrVersionMissing is the write without If-Match: 428
	// PRECONDITION_REQUIRED (specs/api.md §1.4).
	ErrVersionMissing = errors.New("If-Match required")
	// ErrInvalidMove rejects moving a page into its own subtree: 400.
	ErrInvalidMove = errors.New("invalid move")
	// ErrTooManyChildren is the tree endpoint's >1000-children guard: 400.
	ErrTooManyChildren = errors.New("too many children")
	// ErrInvalidCursor is a malformed pagination cursor: 400
	// VALIDATION_FAILED, never 500 (api.md §1.2).
	ErrInvalidCursor = errors.New("invalid cursor")
	// ErrPageTrashed rejects restoring a revision of a trashed page: 409.
	ErrPageTrashed = errors.New("page is in the trash")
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
	IsCollection   bool
	CreatedBy      *uuid.UUID
	UpdatedBy      *uuid.UUID
	CreatedAt      time.Time
	UpdatedAt      time.Time
	HasChildren    bool
	Breadcrumbs    []Breadcrumb
	// Links is the page's live outgoing links (api.md §2.4); set on
	// the full Page responses (Get, Create, Update, Move).
	Links []PageLink
}

// PageLink is one outgoing link: PageID is nil when the link is unresolved
// or the caller cannot read the target.
type PageLink struct {
	Title  string
	PageID *uuid.UUID
}

// UpdateInput is a PUT body (Update validates it): every field is written, an empty
// string clears a nullable one.
type UpdateInput struct {
	Title          string
	Icon           string
	FrontmatterRaw string
	ContentMD      string
}

// MoveInput is a move request (Move validates it). Reparent false keeps the page's
// current parent; Reparent true with ParentID nil moves to the space root.
// AfterID/BeforeID place the page relative to a sibling; SpaceID names the
// destination space when moving to the root of another space.
type MoveInput struct {
	Reparent bool
	ParentID *uuid.UUID
	AfterID  *uuid.UUID
	BeforeID *uuid.UUID
	SpaceID  *uuid.UUID
}

// VersionConflictError is the 409 of a stale If-Match; Current is the
// version the row actually has, reported as details.currentVersion
// (specs/api.md#errors).
type VersionConflictError struct {
	Current int
}

func (e *VersionConflictError) Error() string { return ErrVersionConflict.Error() }

// Unwrap keeps errors.Is(err, ErrVersionConflict) working.
func (e *VersionConflictError) Unwrap() error { return ErrVersionConflict }

// Breadcrumb is one ancestor of a page, outermost first (specs/api.md §1.7).
type Breadcrumb struct {
	ID    uuid.UUID
	Title string
	Icon  *string
}

// CreateInput is a create request (Create validates it). AfterID, when set, places the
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

// Field limits (specs/api.md §2.4; AGENTS.md §6 default for titles).
const (
	maxTitle = 500
	maxIcon  = 32
)

func (in CreateInput) validate() error {
	fields := validation.Errors{}
	fields.Length("title", in.Title, 0, maxTitle)
	fields.Length("icon", in.Icon, 0, maxIcon)
	return fields.Err()
}

func (in UpdateInput) validate() error {
	fields := validation.Errors{}
	fields.Length("title", in.Title, 0, maxTitle)
	fields.Length("icon", in.Icon, 0, maxIcon)
	return fields.Err()
}

func (in MoveInput) validate() error {
	if !in.Reparent && in.ParentID == nil && in.AfterID == nil && in.BeforeID == nil && in.SpaceID == nil {
		return validation.Errors{"body": "at least one field is required"}
	}
	return nil
}

// Service owns page CRUD.
type Service struct {
	pool *pgxpool.Pool
	// Presence is the in-memory presence map backing the heartbeat
	// endpoint and the rename skip rule (M3-T08). Nil disables both.
	Presence *presence.Store
}

// New builds the page service.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// Create inserts a page among its siblings (after AfterID, or last) and
// returns it. The front-matter is parsed for the properties column; invalid
// YAML is ErrFrontmatterInvalid.
func (s *Service) Create(ctx context.Context, actor auth.User, in CreateInput) (Page, error) {
	if err := in.validate(); err != nil {
		return Page{}, err
	}

	q := db.New(s.pool) // pool queries for the link fill after commit...
	// The sibling position is advisory: a concurrent insert may have taken it, so
	// retry once with a freshly computed key (plan M1-T08). Each attempt is one
	// transaction: the page insert and its link/tag reconciliation either commit or roll back together (specs/database.md §11.6).
	var row db.Page
	for attempt := 0; attempt < 2; attempt++ {
		tx, err := s.pool.Begin(ctx) // each attempt owns its transaction...
		if err != nil {
			return Page{}, fmt.Errorf("begin: %w", err)
		}
		row, err = s.CreateInTx(ctx, tx, actor, in) // the position is recomputed inside it...
		if err != nil {
			_ = tx.Rollback(ctx) // roll back the attempt...
			if !pgutil.IsUniqueViolation(err) {
				return Page{}, fmt.Errorf("create page: %w", err)
			}
			continue // and retry with a fresh position...
		}
		if err := tx.Commit(ctx); err != nil { // commit the page and its reconciliation...
			return Page{}, fmt.Errorf("commit: %w", err)
		}
		p, err := s.fromRow(row, nil) // shape the response after commit...
		if err != nil {
			return Page{}, err
		}
		if err := s.fillLinks(ctx, q, actor, &p); err != nil {
			return Page{}, err
		}
		return p, nil
	}
	return Page{}, fmt.Errorf("create page: position keeps losing the race")
}

// CreateInTx creates a page inside the caller's transaction (R6-F17): it
// checks access, computes the sibling position and runs createAndReconcile on
// exec, so the page row, its links and tags, title-link resolution and search
// job all commit or roll back with the caller. The input is validated; the
// caller owns commit and rollback, and does not need fromRow/fillLinks.
func (s *Service) CreateInTx(ctx context.Context, exec db.DBTX, actor auth.User, in CreateInput) (db.Page, error) {
	if err := in.validate(); err != nil {
		return db.Page{}, err
	}
	q := db.New(exec) // everything runs on the caller's transaction or pool...
	if err := s.checkCreate(ctx, q, actor, in); err != nil {
		return db.Page{}, err
	}
	parsedProps, properties, err := marshalProperties(in.FrontmatterRaw) // the front matter is parsed once...
	if err != nil {
		return db.Page{}, err
	}
	position, err := s.nextPosition(ctx, q, in) // the advisory sibling key...
	if err != nil {
		return db.Page{}, fmt.Errorf("create page: %w", err)
	}
	return s.createAndReconcile(ctx, exec, actor, in, position, properties, parsedProps) // insert and reconcile without committing...
}

// createAndReconcile inserts the page on exec — a transaction or pool owned by
// the caller (R6-F17) — and records its links, tags and search job in it.
func (s *Service) createAndReconcile(ctx context.Context, exec db.DBTX, actor auth.User, in CreateInput, position string, properties []byte, parsedProps map[string]any) (db.Page, error) {
	q := db.New(exec) // exec commits or rolls back; this does not...
	row, err := q.CreatePage(ctx, db.CreatePageParams{
		SpaceID:        pgutil.UUID(in.SpaceID),
		ParentID:       nullUUIDPtr(in.ParentID),
		Position:       position,
		Title:          in.Title,
		Icon:           pgutil.Text(in.Icon),
		FrontmatterRaw: in.FrontmatterRaw,
		Properties:     properties,
		ContentMd:      in.ContentMD,
		CreatedBy:      pgutil.UUID(actor.ID),
		UpdatedBy:      pgutil.UUID(actor.ID),
	})
	if err != nil {
		return db.Page{}, err
	}
	pageID := uuid.UUID(row.ID.Bytes) // links and tags reconcile in the same transaction...
	if err := s.reconcileLinks(ctx, q, actor, pageID, in.SpaceID, in.ContentMD, parsedProps); err != nil {
		return db.Page{}, err
	}
	if err := s.resolveTitleLinks(ctx, q, in.Title); err != nil { // title links resolve with them...
		return db.Page{}, err
	}
	// Transactional outbox for the search index (architecture.md §8 rule 4): enqueued on exec so it lands with the page...
	if _, err := job.Enqueue(ctx, exec, ref.JobKindSearchIndex, searchDoc{PageID: pageID.String()}, time.Time{}); err != nil {
		return db.Page{}, err
	}
	return row, nil // the caller commits (R6-F17)...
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
	parent, err := q.GetPage(ctx, pgutil.UUID(*in.ParentID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("get parent: %w", err)
	}
	if pgutil.FromUUID(parent.SpaceID) != in.SpaceID {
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
		anchor, err := q.GetPage(ctx, pgutil.UUID(*in.AfterID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", ErrNotFound
			}
			return "", fmt.Errorf("get anchor: %w", err)
		}
		if pgutil.FromUUID(anchor.SpaceID) != in.SpaceID || !equalPtrUUID(anchor.ParentID, nullUUIDPtr(in.ParentID)) {
			return "", ErrNotFound // anchors are siblings of the new page
		}
		next, err := q.NextSiblingPosition(ctx, db.NextSiblingPositionParams{
			SpaceID:  pgutil.UUID(in.SpaceID),
			ParentID: nullUUIDPtr(in.ParentID),
			Position: anchor.Position,
		})
		if err != nil {
			return "", fmt.Errorf("next sibling: %w", err)
		}
		return fracindex.KeyBetween(anchor.Position, textString(next))
	}
	max, err := q.MaxSiblingPosition(ctx, db.MaxSiblingPositionParams{
		SpaceID:  pgutil.UUID(in.SpaceID),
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
	row, err := q.GetPage(ctx, pgutil.UUID(id))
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
	crumbs, err := q.PageBreadcrumbs(ctx, pgutil.UUID(id))
	if err != nil {
		return Page{}, fmt.Errorf("breadcrumbs: %w", err)
	}
	breadcrumbs := make([]Breadcrumb, 0, len(crumbs))
	for _, c := range crumbs {
		breadcrumbs = append(breadcrumbs, Breadcrumb{
			ID:    pgutil.FromUUID(c.ID),
			Title: c.Title,
			Icon:  pgutil.TextPtr(c.Icon),
		})
	}
	p, err := s.fromRow(row, breadcrumbs)
	if err != nil {
		return Page{}, err
	}
	if p.HasChildren, err = q.PageHasChildren(ctx, row.ID); err != nil {
		return Page{}, fmt.Errorf("has children: %w", err)
	}
	if err := s.fillLinks(ctx, q, actor, &p); err != nil {
		return Page{}, err
	}
	return p, nil
}

// Delete soft-deletes the page and its whole subtree with one timestamp.
func (s *Service) Delete(ctx context.Context, actor auth.User, id uuid.UUID) error {
	q := db.New(s.pool)
	if _, err := q.GetPage(ctx, pgutil.UUID(id)); err != nil {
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

	ids, err := q.PageSubtreeIDs(ctx, pgutil.UUID(id))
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

// Update writes title, icon, front-matter and body under optimistic
// concurrency control: ifVersion is the client's If-Match version, the
// stored row's version is bumped on success (specs/api.md §1.4). The write
// and the link/tag reconciliation share one transaction
// (specs/database.md §11.6).
func (s *Service) Update(ctx context.Context, actor auth.User, id uuid.UUID, ifVersion int, in UpdateInput) (Page, error) {
	return s.save(ctx, actor, id, ifVersion, in, true)
}

// save is the body of Update. coalesce=false forces a new revision row.
func (s *Service) save(ctx context.Context, actor auth.User, id uuid.UUID, ifVersion int, in UpdateInput, coalesce bool) (Page, error) {
	if err := in.validate(); err != nil {
		return Page{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Page{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	row, err := q.GetPage(ctx, pgutil.UUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Page{}, ErrNotFound
		}
		return Page{}, fmt.Errorf("get page: %w", err)
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable, err := checker.CanReadPage(ctx, id)
	if err != nil {
		return Page{}, err
	}
	if !readable {
		return Page{}, ErrNotFound
	}
	editable, err := checker.CanEditPage(ctx, id)
	if err != nil {
		return Page{}, err
	}
	if !editable {
		return Page{}, ErrForbidden
	}

	if ifVersion == 0 {
		return Page{}, ErrVersionMissing
	}
	if int(row.Version) != ifVersion {
		return Page{}, &VersionConflictError{Current: int(row.Version)}
	}
	parsedProps, properties, err := marshalProperties(in.FrontmatterRaw)
	if err != nil {
		return Page{}, err
	}

	n, err := q.UpdatePageContent(ctx, db.UpdatePageContentParams{
		ID:             pgutil.UUID(id),
		Title:          in.Title,
		Icon:           pgutil.Text(in.Icon),
		FrontmatterRaw: in.FrontmatterRaw,
		Properties:     properties,
		ContentMd:      in.ContentMD,
		UpdatedBy:      pgutil.UUID(actor.ID),
		Version:        int32(ifVersion),
	})
	if err != nil {
		return Page{}, fmt.Errorf("update page: %w", err)
	}
	if n == 0 {
		// Lost a concurrent write between the read and the update.
		return Page{}, &VersionConflictError{Current: int(row.Version) + 1}
	}
	if err := s.reconcileLinks(ctx, q, actor, id, pgutil.FromUUID(row.SpaceID), in.ContentMD, parsedProps); err != nil {
		return Page{}, err
	}
	// Revision snapshot inside the save transaction (specs/database.md §5.1);
	// PUT /pages/{id}/raw lands here too, so raw saves are covered.
	if err := s.recordRevision(ctx, q, id, int(row.Version)+1, in.Title, in.FrontmatterRaw, in.ContentMD, actor.ID, coalesce); err != nil {
		return Page{}, err
	}
	if row.Title != in.Title {
		// A rename resolves other pages' unresolved links to the new
		// title (specs/markdown.md §3.1) and enqueues the propagation job
		// that rewrites resolved links' display text; links to the old
		// title's text is rewritten by the job, not here.
		if err := s.resolveTitleLinks(ctx, q, in.Title); err != nil {
			return Page{}, err
		}
		if _, err := job.Enqueue(ctx, tx, ref.JobKindRenameLinks, renamePayload{
			PageID:   id.String(),
			OldTitle: row.Title,
			NewTitle: in.Title,
		}, time.Time{}); err != nil {
			return Page{}, err
		}
	}
	// Transactional outbox for the search index (architecture.md §8 rule 4).
	if _, err := job.Enqueue(ctx, tx, ref.JobKindSearchIndex, searchDoc{PageID: id.String()}, time.Time{}); err != nil {
		return Page{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Page{}, fmt.Errorf("commit: %w", err)
	}
	return s.Get(ctx, actor, id)
}

// UpdateProperties patches the page's front-matter in place
// (specs/markdown.md §2.2): set replaces/adds top-level keys, unset removes
// them; untouched lines keep their order and comments. The result is
// reparsed and the link/tag reconciliation runs like on a full save, so tag
// edits reach the tag index. Invalid YAML is ErrFrontmatterInvalid.
func (s *Service) UpdateProperties(ctx context.Context, actor auth.User, id uuid.UUID, ifVersion int, set map[string]any, unset []string) (Page, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Page{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	row, err := q.GetPage(ctx, pgutil.UUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Page{}, ErrNotFound
		}
		return Page{}, fmt.Errorf("get page: %w", err)
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable, err := checker.CanReadPage(ctx, id)
	if err != nil {
		return Page{}, err
	}
	if !readable {
		return Page{}, ErrNotFound
	}
	editable, err := checker.CanEditPage(ctx, id)
	if err != nil {
		return Page{}, err
	}
	if !editable {
		return Page{}, ErrForbidden
	}
	if ifVersion == 0 {
		return Page{}, ErrVersionMissing
	}
	if int(row.Version) != ifVersion {
		return Page{}, &VersionConflictError{Current: int(row.Version)}
	}
	fm, err := frontmatter.Patch(row.FrontmatterRaw, set, unset)
	if err != nil {
		return Page{}, fmt.Errorf("%w: %v", ErrFrontmatterInvalid, err)
	}
	parsedProps, properties, err := marshalProperties(fm)
	if err != nil {
		return Page{}, err
	}
	n, err := q.UpdatePageContent(ctx, db.UpdatePageContentParams{
		ID:             pgutil.UUID(id),
		Title:          row.Title,
		Icon:           row.Icon,
		FrontmatterRaw: fm,
		Properties:     properties,
		ContentMd:      row.ContentMd,
		UpdatedBy:      pgutil.UUID(actor.ID),
		Version:        int32(ifVersion),
	})
	if err != nil {
		return Page{}, fmt.Errorf("update page properties: %w", err)
	}
	if n == 0 {
		// Lost a concurrent write between the read and the update.
		return Page{}, &VersionConflictError{Current: int(row.Version) + 1}
	}
	if err := s.reconcileLinks(ctx, q, actor, id, pgutil.FromUUID(row.SpaceID), row.ContentMd, parsedProps); err != nil {
		return Page{}, err
	}
	// A properties PATCH only changes the front-matter, so a coalesced
	// revision picks up the new front-matter while title and content stay
	// (specs/database.md §5.1).
	if err := s.recordRevision(ctx, q, id, int(row.Version)+1, row.Title, fm, row.ContentMd, actor.ID, true); err != nil {
		return Page{}, err
	}
	// Transactional outbox for the search index (architecture.md §8 rule 4).
	if _, err := job.Enqueue(ctx, tx, ref.JobKindSearchIndex, searchDoc{PageID: id.String()}, time.Time{}); err != nil {
		return Page{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Page{}, fmt.Errorf("commit: %w", err)
	}
	return s.Get(ctx, actor, id)
}

// WriteRow saves one collection row inside the caller's transaction (COL§2.3,
// COL§7): the front-matter is patched with set/unset and the title applied as
// given, the write happens under the row's version (a stale read is
// ErrVersionConflict), links and tags are reconciled, SEARCH_INDEX is enqueued
// in the transactional outbox, a changed title gets rename propagation like
// Update does, and — only when revision is true — one non-coalesced revision
// row is recorded. The caller commits or rolls back exec; an actor with a nil
// ID writes without attribution (NULL updated_by).
func (s *Service) WriteRow(ctx context.Context, exec db.DBTX, row db.Page, title string, set map[string]any, unset []string, actor auth.User, revision bool) error {
	q := db.New(exec)
	id := pgutil.FromUUID(row.ID)

	fm, err := frontmatter.Patch(row.FrontmatterRaw, set, unset)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrFrontmatterInvalid, err)
	}
	parsedProps, properties, err := marshalProperties(fm)
	if err != nil {
		return fmt.Errorf("marshal properties of %s: %w", id, err)
	}

	updatedBy := pgtype.UUID{} // NULL for writes without an actor
	if actor.ID != uuid.Nil {
		updatedBy = pgutil.UUID(actor.ID)
	}
	n, err := q.UpdatePageContent(ctx, db.UpdatePageContentParams{
		ID:             row.ID,
		Title:          title,
		Icon:           row.Icon,
		FrontmatterRaw: fm,
		Properties:     properties,
		ContentMd:      row.ContentMd, // the body is never touched
		UpdatedBy:      updatedBy,
		Version:        row.Version,
	})
	if err != nil {
		return fmt.Errorf("update row %s: %w", id, err)
	}
	if n == 0 { // lost a concurrent write between the read and this update
		return &VersionConflictError{Current: int(row.Version) + 1}
	}

	if err := s.reconcileLinks(ctx, q, actor, id, pgutil.FromUUID(row.SpaceID), row.ContentMd, parsedProps); err != nil {
		return err
	}
	if revision { // imports record one snapshot per updated row, never coalesced (COL§7)
		if err := s.recordRevision(ctx, q, id, int(row.Version)+1, title, fm, row.ContentMd, actor.ID, false); err != nil {
			return fmt.Errorf("revision of %s: %w", id, err)
		}
	}
	if row.Title != title { // rename propagation like Update (specs/markdown.md §3.1)
		if err := s.resolveTitleLinks(ctx, q, title); err != nil {
			return err
		}
		if _, err := job.Enqueue(ctx, exec, ref.JobKindRenameLinks, renamePayload{
			PageID:   id.String(),
			OldTitle: row.Title,
			NewTitle: title,
		}, time.Time{}); err != nil {
			return fmt.Errorf("enqueue rename job for %s: %w", id, err)
		}
	}
	// Transactional outbox for the search index (architecture.md §8 rule 4).
	if _, err := job.Enqueue(ctx, exec, ref.JobKindSearchIndex, searchDoc{PageID: id.String()}, time.Time{}); err != nil {
		return fmt.Errorf("enqueue search job for %s: %w", id, err)
	}
	return nil
}

// moveLockKey is the advisory lock serialising page moves.
const moveLockKey = 7261956

// Move reparents/repositions a page and, when the destination space
// differs, carries the whole subtree along. Moving into the page's own
// subtree is ErrInvalidMove. Reparent false keeps the current parent;
// Reparent true with ParentID nil moves to the space root.
func (s *Service) Move(ctx context.Context, actor auth.User, id uuid.UUID, in MoveInput) (Page, error) {
	if err := in.validate(); err != nil {
		return Page{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Page{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	// One move at a time: the cycle check is only true while no other move
	// is changing the tree.
	if err := q.AdvisoryXactLock(ctx, moveLockKey); err != nil {
		return Page{}, fmt.Errorf("move lock: %w", err)
	}
	row, err := q.GetPage(ctx, pgutil.UUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Page{}, ErrNotFound
		}
		return Page{}, fmt.Errorf("get page: %w", err)
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	readable, err := checker.CanReadPage(ctx, id)
	if err != nil {
		return Page{}, err
	}
	if !readable {
		return Page{}, ErrNotFound
	}
	editable, err := checker.CanEditPage(ctx, id)
	if err != nil {
		return Page{}, err
	}
	if !editable {
		return Page{}, ErrForbidden
	}
	sourceSpace := pgutil.FromUUID(row.SpaceID)

	// Destination parent: the request's when reparenting, otherwise the
	// page's current one.
	destParent := row.ParentID
	if in.Reparent {
		destParent = nullUUIDPtr(in.ParentID)
	}

	// Destination space: the parent's space when there is one, otherwise
	// the explicit SpaceID, otherwise the source space.
	destSpace := sourceSpace
	var destParentPtr *uuid.UUID
	if destParent.Valid {
		parentID := pgutil.FromUUID(destParent)
		destParentPtr = &parentID
		parent, err := q.GetPage(ctx, destParent)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return Page{}, ErrNotFound
			}
			return Page{}, fmt.Errorf("get destination parent: %w", err)
		}
		destSpace = pgutil.FromUUID(parent.SpaceID)
		parentOK, err := checker.CanEditPage(ctx, parentID)
		if err != nil {
			return Page{}, err
		}
		if !parentOK {
			// Unreadable destinations are 404, not 403 (specs/api.md §1.6),
			// so a move never reveals a page the caller cannot see.
			readable, err := checker.CanReadPage(ctx, parentID)
			if err != nil {
				return Page{}, err
			}
			if readable {
				return Page{}, ErrForbidden
			}
			return Page{}, ErrNotFound
		}
	} else if in.SpaceID != nil {
		destSpace = *in.SpaceID
	}
	if in.SpaceID != nil && *in.SpaceID != destSpace {
		return Page{}, validation.Errors{"spaceId": "must be the space of the destination parent"}
	}
	editableDest, err := checker.CanEditSpace(ctx, destSpace)
	if err != nil {
		return Page{}, err
	}
	if !editableDest {
		readableDest, err := checker.CanReadSpace(ctx, destSpace)
		if err != nil {
			return Page{}, err
		}
		if readableDest {
			return Page{}, ErrForbidden
		}
		return Page{}, ErrNotFound
	}

	// Nothing into one's own subtree: neither the parent nor a sibling
	// anchor may live inside the moved page's descendants.
	subtree, err := q.PageSubtreeIDs(ctx, pgutil.UUID(id))
	if err != nil {
		return Page{}, fmt.Errorf("subtree: %w", err)
	}
	inSubtree := func(u *uuid.UUID) bool {
		if u == nil {
			return false
		}
		for _, sid := range subtree {
			if pgutil.FromUUID(sid) == *u {
				return true
			}
		}
		return false
	}
	if inSubtree(destParentPtr) || inSubtree(in.AfterID) || inSubtree(in.BeforeID) {
		return Page{}, ErrInvalidMove
	}

	// Position among the destination siblings.
	position, err := s.destinationPosition(ctx, q, destSpace, destParentPtr, in.AfterID, in.BeforeID)
	if err != nil {
		return Page{}, err
	}

	// The page itself goes first, with its new position: changing its space
	// alone could collide with a root page already holding the old one.
	if err := q.MovePage(ctx, db.MovePageParams{
		ID:        pgutil.UUID(id),
		ParentID:  destParent,
		SpaceID:   pgutil.UUID(destSpace),
		Position:  position,
		UpdatedBy: pgutil.UUID(actor.ID),
	}); err != nil {
		return Page{}, fmt.Errorf("move page: %w", err)
	}
	if destSpace != sourceSpace {
		if err := q.MoveSubtreeSpace(ctx, db.MoveSubtreeSpaceParams{
			PageID:    pgutil.UUID(id),
			SpaceID:   pgutil.UUID(destSpace),
			UpdatedBy: pgutil.UUID(actor.ID),
		}); err != nil {
			return Page{}, fmt.Errorf("move subtree: %w", err)
		}
		// A cross-space move unpublishes the whole moved subtree: the
		// shares of every page in it are soft-deleted in this
		// transaction (API§2.8 "Moving a page to another space…").
		if err := q.UnpublishSubtreeShares(ctx, pgutil.UUID(id)); err != nil {
			return Page{}, fmt.Errorf("unpublish moved subtree: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Page{}, fmt.Errorf("commit: %w", err)
	}
	return s.Get(ctx, actor, id)
}

// destinationPosition places the moved page among its destination
// siblings, honouring afterId/beforeId anchors and appending last when
// neither is given.
func (s *Service) destinationPosition(ctx context.Context, q *db.Queries, spaceID uuid.UUID, parentID, afterID, beforeID *uuid.UUID) (string, error) {
	switch {
	case afterID != nil:
		anchor, err := siblingAnchor(ctx, q, spaceID, nullUUIDPtr(parentID), pgutil.UUID(*afterID))
		if err != nil {
			return "", err
		}
		next, err := q.NextSiblingPosition(ctx, db.NextSiblingPositionParams{
			SpaceID: pgutil.UUID(spaceID), ParentID: nullUUIDPtr(parentID), Position: anchor.Position,
		})
		if err != nil {
			return "", fmt.Errorf("next sibling: %w", err)
		}
		return fracindex.KeyBetween(anchor.Position, textString(next))
	case beforeID != nil:
		anchor, err := siblingAnchor(ctx, q, spaceID, nullUUIDPtr(parentID), pgutil.UUID(*beforeID))
		if err != nil {
			return "", err
		}
		prev, err := q.PrevSiblingPosition(ctx, db.PrevSiblingPositionParams{
			SpaceID: pgutil.UUID(spaceID), ParentID: nullUUIDPtr(parentID), Position: anchor.Position,
		})
		if err != nil {
			return "", fmt.Errorf("prev sibling: %w", err)
		}
		return fracindex.KeyBetween(textString(prev), anchor.Position)
	default:
		max, err := q.MaxSiblingPosition(ctx, db.MaxSiblingPositionParams{
			SpaceID: pgutil.UUID(spaceID), ParentID: nullUUIDPtr(parentID),
		})
		if err != nil {
			return "", fmt.Errorf("max sibling: %w", err)
		}
		return fracindex.KeyBetween(textString(max), "")
	}
}

// siblingAnchor loads an anchor page and checks it is a live sibling of the
// destination (same space, same parent).
func siblingAnchor(ctx context.Context, q *db.Queries, spaceID uuid.UUID, parentID, anchorID pgtype.UUID) (*db.Page, error) {
	row, err := q.GetPage(ctx, anchorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get anchor: %w", err)
	}
	if pgutil.FromUUID(row.SpaceID) != spaceID || !equalPtrUUID(row.ParentID, parentID) {
		return nil, ErrInvalidMove
	}
	return &row, nil
}

// ListChildren returns the direct children of (space, parent) ordered by
// position, each with hasChildren. More than 1000 children is
// ErrTooManyChildren (specs/api.md §2.4).
func (s *Service) ListChildren(ctx context.Context, actor auth.User, spaceID uuid.UUID, parentID *uuid.UUID) ([]Page, error) {
	q := db.New(s.pool)
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	ok, err := checker.CanReadSpace(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	rows, err := q.ListChildren(ctx, db.ListChildrenParams{
		SpaceID:  pgutil.UUID(spaceID),
		ParentID: nullUUIDPtr(parentID),
	})
	if err != nil {
		return nil, fmt.Errorf("list children: %w", err)
	}
	if len(rows) > 1000 {
		return nil, ErrTooManyChildren
	}
	pages := make([]Page, 0, len(rows))
	for _, row := range rows {
		p, err := s.fromRow(childPage(row), nil)
		if err != nil {
			return nil, err
		}
		p.HasChildren = row.HasChildren
		pages = append(pages, p)
	}
	return pages, nil
}

// fromRow maps a db row plus optional breadcrumbs into a Page, parsing the
// properties column.
func (s *Service) fromRow(row db.Page, breadcrumbs []Breadcrumb) (Page, error) {
	p := Page{
		ID:             pgutil.FromUUID(row.ID),
		SpaceID:        pgutil.FromUUID(row.SpaceID),
		ParentID:       pgutil.Ptr(row.ParentID),
		Title:          row.Title,
		Icon:           pgutil.TextPtr(row.Icon),
		Position:       row.Position,
		FrontmatterRaw: row.FrontmatterRaw,
		ContentMD:      row.ContentMd,
		Version:        int(row.Version),
		CreatedBy:      pgutil.Ptr(row.CreatedBy),
		UpdatedBy:      pgutil.Ptr(row.UpdatedBy),
		CreatedAt:      row.CreatedAt.Time,
		UpdatedAt:      row.UpdatedAt.Time,
		Breadcrumbs:    breadcrumbs,
		IsCollection:   row.IsCollection.Bool,
	}
	if len(row.Properties) > 0 {
		p.Properties = map[string]any{}
		if err := json.Unmarshal(row.Properties, &p.Properties); err != nil {
			return Page{}, fmt.Errorf("parse properties: %w", err)
		}
	}
	return p, nil
}

// searchDoc is the SEARCH_INDEX outbox job payload
// (architecture.md §8 rule 4): the page whose index needs a push.
type searchDoc struct {
	PageID string `json:"pageId"`
}

// marshalProperties parses the front-matter into the properties column:
// the parsed mapping for internal/markdown and its JSON encoding for the
// database. Invalid YAML is ErrFrontmatterInvalid; an empty file yields
// the empty object.
func marshalProperties(frontmatterRaw string) (map[string]any, []byte, error) {
	props := map[string]any{}
	if frontmatterRaw != "" {
		parsed, err := frontmatter.Parse(frontmatterRaw)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %v", ErrFrontmatterInvalid, err)
		}
		props = parsed
	}
	b, err := json.Marshal(props)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal properties: %w", err)
	}
	return props, b, nil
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

func equalPtrUUID(a, b pgtype.UUID) bool {
	if !a.Valid && !b.Valid {
		return true
	}
	return a.Valid && b.Valid && a.Bytes == b.Bytes
}

// childPage re-packs a tree row into the plain page row shape fromRow expects.
func childPage(r db.ListChildrenRow) db.Page {
	return db.Page{
		ID: r.ID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, DeletedAt: r.DeletedAt,
		SpaceID: r.SpaceID, ParentID: r.ParentID, Position: r.Position, Title: r.Title,
		Icon: r.Icon, FrontmatterRaw: r.FrontmatterRaw, Properties: r.Properties,
		ContentMd: r.ContentMd, Version: r.Version, Search: r.Search,
		CreatedBy: r.CreatedBy, UpdatedBy: r.UpdatedBy, IsCollection: r.IsCollection,
	}
}

// recentPage re-packs a recent-view row into the plain page row shape.
func recentPage(r db.ListRecentPageViewsRow) db.Page {
	return db.Page{
		ID: r.ID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, DeletedAt: r.DeletedAt,
		SpaceID: r.SpaceID, ParentID: r.ParentID, Position: r.Position, Title: r.Title,
		Icon: r.Icon, FrontmatterRaw: r.FrontmatterRaw, Properties: r.Properties,
		ContentMd: r.ContentMd, Version: r.Version, Search: r.Search,
		CreatedBy: r.CreatedBy, UpdatedBy: r.UpdatedBy, IsCollection: r.IsCollection,
	}
}

// maxRecent caps GET /me/recent (specs/api.md §2.4).
const maxRecent = 20

// RecordView upserts the actor's view of pageID for the recent list
// (specs/api.md §2.4): repeat views only move viewed_at.
func (s *Service) RecordView(ctx context.Context, actor auth.User, pageID uuid.UUID) error {
	q := db.New(s.pool)
	if err := q.TouchPageView(ctx, db.TouchPageViewParams{
		UserID: pgutil.UUID(actor.ID),
		PageID: pgutil.UUID(pageID),
	}); err != nil {
		return fmt.Errorf("touch page view: %w", err)
	}
	return nil
}

// Recent returns the pages the actor viewed most recently, newest view
// first, limited to pages the actor can read and at most maxRecent items.
func (s *Service) Recent(ctx context.Context, actor auth.User, limit int) ([]Page, error) {
	if limit <= 0 || limit > maxRecent {
		limit = maxRecent
	}
	q := db.New(s.pool)
	rows, err := q.ListRecentPageViews(ctx, db.ListRecentPageViewsParams{
		UserID:  pgutil.UUID(actor.ID),
		Limit:   int32(limit),
		Isadmin: actor.Role == ref.UserRoleAdmin,
	})
	if err != nil {
		return nil, fmt.Errorf("list recent pages: %w", err)
	}
	pages := make([]Page, 0, len(rows))
	for _, row := range rows {
		p, err := s.fromRow(recentPage(row), nil)
		if err != nil {
			return nil, err
		}
		p.HasChildren = row.HasChildren
		pages = append(pages, p)
	}
	return pages, nil
}
