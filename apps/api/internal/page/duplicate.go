// duplicate.go — the duplicate path (specs/api.md §2.4). Copies a page and
// its live subtree within its space, in one transaction: new ids for every
// copied page, view and attachment, the root copy placed directly after the
// original, links and tags re-derived from the copied content. Collections
// bring their schema and views; attachments are re-pointed at the same
// stored blobs.

package page

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/fracindex"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// maxDuplicatePages is the subtree size limit for one duplicate
// (specs/api.md §2.4).
const maxDuplicatePages = 500

// Duplicate copies the page and its live subtree within its space and
// returns the copy (specs/api.md §2.4). The copy is placed directly after
// the original among its siblings; descendants keep their titles, positions
// and structure under their copied parent. Links and tags are re-derived
// from the copied content, so links inside the copy point at the copies and
// links to pages outside the subtree stay untouched.
func (s *Service) Duplicate(ctx context.Context, actor auth.User, id uuid.UUID) (Page, error) {
	q := db.New(s.pool)
	checker := authz.For(q, actor)

	// Authz first, outside the transaction: missing or unreadable is 404,
	// visible but not editable is 403 (specs/api.md §2.4, §1.6).
	if _, err := loadEditable(ctx, q, checker, id); err != nil {
		return Page{}, err
	}

	// One transaction for the whole subtree (specs/database.md §11.6). The
	// root copy's sibling position can lose a race with a concurrent create,
	// so retry once with a freshly computed key, like Create (plan M1-T08).
	var row db.Page
	for attempt := 0; attempt < 2; attempt++ {
		err := database.InTx(ctx, s.pool, func(tx pgx.Tx, _ *db.Queries) error {
			var err error
			row, err = s.duplicateInTx(ctx, tx, actor, id)
			return err
		})
		if pgutil.IsUniqueViolation(err) {
			continue
		}
		if err != nil {
			return Page{}, fmt.Errorf("duplicate page: %w", err)
		}
		break
	}
	if row.ID.Bytes == [16]byte{} {
		return Page{}, fmt.Errorf("duplicate page: position keeps losing the race")
	}

	p, err := s.fromRow(row, nil)
	if err != nil {
		return Page{}, err
	}
	if err := s.fillLinks(ctx, q, actor, &p); err != nil {
		return Page{}, err
	}
	return p, nil
}

// duplicateInTx copies the subtree on exec: it inserts every copied page
// (parents before children), then reconciles each copy's links and tags and
// enqueues its search job. All of it commits or rolls back with the caller.
func (s *Service) duplicateInTx(ctx context.Context, exec db.DBTX, actor auth.User, id uuid.UUID) (db.Page, error) {
	q := db.New(exec)

	subtree, err := q.DuplicateSubtree(ctx, pgutil.UUID(id))
	if err != nil {
		return db.Page{}, fmt.Errorf("load subtree: %w", err)
	}
	if len(subtree) == 0 {
		return db.Page{}, ErrNotFound
	}
	if len(subtree) > maxDuplicatePages {
		return db.Page{}, validation.Errors{"pageId": "More than 500 pages cannot be duplicated at once"}
	}

	// Assign every new id up front, the way the ZIP importer does, so links
	// inside the copy can be rewritten before the inserts (MD§7). Pages,
	// views and attachments all take part: their ids appear in copied text
	// as [[…|uuid]], thicket-view fences and /api/v1/files/<id>/… links.
	newIDs := make(map[[16]byte]uuid.UUID, len(subtree))
	replacements := make([]string, 0, 2*len(subtree))
	for _, page := range subtree {
		fresh, err := uuid.NewV7() // UUIDv7 (AGENTS §6), like the importer
		if err != nil {
			return db.Page{}, fmt.Errorf("new page id: %w", err)
		}
		newIDs[page.ID.Bytes] = fresh
		replacements = append(replacements, pgutil.FromUUID(page.ID).String(), fresh.String())
	}

	// Collections in the subtree bring their live schema and views, the
	// way the ZIP importer restores them (MD§6). Each view gets a new id
	// before the content rewrite runs, so ```thicket-view fences and view
	// definitions in the copy name the copies.
	type collectionCopy struct {
		pageIndex int
		schema    db.CollectionSchema
		hasSchema bool
		views     []db.CollectionView
		newViewID map[int]uuid.UUID
	}
	var collections []collectionCopy
	for i, page := range subtree {
		if !page.IsCollection {
			continue
		}
		cc := collectionCopy{pageIndex: i, newViewID: map[int]uuid.UUID{}}
		schema, err := q.GetLiveCollectionSchemaByPage(ctx, page.ID)
		switch {
		case err == nil:
			cc.schema, cc.hasSchema = schema, true
		case errors.Is(err, pgx.ErrNoRows):
		default:
			return db.Page{}, fmt.Errorf("load schema: %w", err)
		}
		views, err := q.ListLiveCollectionViews(ctx, page.ID)
		if err != nil {
			return db.Page{}, fmt.Errorf("load views: %w", err)
		}
		for j, view := range views {
			fresh, err := uuid.NewV7() // UUIDv7 (AGENTS §6), like the importer
			if err != nil {
				return db.Page{}, fmt.Errorf("new view id: %w", err)
			}
			cc.newViewID[j] = fresh
			replacements = append(replacements, pgutil.FromUUID(view.ID).String(), fresh.String())
		}
		cc.views = views
		collections = append(collections, cc)
	}

	// Attachment rows of the subtree are inserted again for the copies with
	// new ids, pointing at the same stored blobs; no file bytes are copied
	// (specs/api.md §2.4).
	attachments, err := q.ListAttachmentsForPages(ctx, pageIDList(subtree))
	if err != nil {
		return db.Page{}, fmt.Errorf("load attachments: %w", err)
	}
	type attachmentCopy struct {
		old   db.Attachment
		newID uuid.UUID
		owner int // subtree index of the owning page
	}
	var attachmentCopies []attachmentCopy
	for _, att := range attachments {
		fresh, err := uuid.NewV7() // UUIDv7 (AGENTS §6), like the importer
		if err != nil {
			return db.Page{}, fmt.Errorf("new attachment id: %w", err)
		}
		owner := -1
		for i, page := range subtree {
			if page.ID.Bytes == att.PageID.Bytes {
				owner = i
				break
			}
		}
		if owner < 0 {
			continue
		}
		attachmentCopies = append(attachmentCopies, attachmentCopy{old: att, newID: fresh, owner: owner})
		replacements = append(replacements, pgutil.FromUUID(att.ID).String(), fresh.String())
	}

	// Old ids appearing in copied text become their new ids, whatever case
	// they were written in; every other id and all link display text stays
	// as it is (specs/api.md §2.4).
	rewrite := makeRewriter(replacements)

	// The root copy lands directly after the original among its siblings.
	root := subtree[0]
	next, err := q.NextSiblingPosition(ctx, db.NextSiblingPositionParams{
		SpaceID:  root.SpaceID,
		ParentID: root.ParentID,
		Position: root.Position,
	})
	if err != nil {
		return db.Page{}, fmt.Errorf("next sibling: %w", err)
	}
	rootPosition, err := fracindex.KeyBetween(root.Position, textString(next))
	if err != nil {
		return db.Page{}, fmt.Errorf("position: %w", err)
	}

	copies := make([]db.Page, 0, len(subtree))
	var rootCopy db.Page
	for i, page := range subtree {
		parentID := page.ParentID
		position := page.Position
		title := page.Title
		if i == 0 {
			// The root copy keeps the original's parent and title pattern,
			// at its new position.
			position = rootPosition
			title = copyTitle(page.Title)
		} else {
			// Descendants hang under their copied parent, keeping their
			// positions among the copied siblings.
			mapped, ok := newIDs[page.ParentID.Bytes]
			if !ok {
				return db.Page{}, fmt.Errorf("copy parent %v not in subtree", page.ParentID)
			}
			parentID = pgutil.UUID(mapped)
		}

		frontmatter := rewrite(page.FrontmatterRaw)
		_, properties, err := marshalProperties(frontmatter)
		if err != nil {
			return db.Page{}, err
		}
		copied, err := q.InsertDuplicatedPage(ctx, db.InsertDuplicatedPageParams{
			ID:             pgutil.UUID(newIDs[page.ID.Bytes]),
			SpaceID:        page.SpaceID,
			ParentID:       parentID,
			Position:       position,
			Title:          title,
			Icon:           page.Icon,
			FrontmatterRaw: frontmatter,
			Properties:     properties,
			ContentMd:      rewrite(page.ContentMd),
			IsCollection:   page.IsCollection,
			CreatedBy:      pgutil.UUID(actor.ID),
			UpdatedBy:      pgutil.UUID(actor.ID),
		})
		if err != nil {
			return db.Page{}, fmt.Errorf("insert copy: %w", err)
		}
		copies = append(copies, copied)
		if i == 0 {
			rootCopy = copied
		}
	}

	// The copied collections get their schema and views on the copied page,
	// in position order, like the importer's restore path (MD§6). View ids
	// were assigned above, so thicket-view blocks in the copied content
	// already name them. Page ids inside a view definition become the
	// copies', so a copied view of a copied collection stays coherent.
	for _, cc := range collections {
		copiedPage := pgutil.FromUUID(copies[cc.pageIndex].ID)
		if cc.hasSchema {
			if _, err := q.CreateCollectionSchema(ctx, db.CreateCollectionSchemaParams{
				PageID:    pgutil.UUID(copiedPage),
				Schema:    cc.schema.Schema,
				CreatedBy: pgutil.UUID(actor.ID),
				UpdatedBy: pgutil.UUID(actor.ID),
			}); err != nil {
				return db.Page{}, fmt.Errorf("copy schema: %w", err)
			}
		}
		for j, view := range cc.views {
			if _, err := q.CreateCollectionViewImported(ctx, db.CreateCollectionViewImportedParams{
				ID:               pgutil.UUID(cc.newViewID[j]),
				CollectionPageID: pgutil.UUID(copiedPage),
				Name:             view.Name,
				ViewTypeKey:      view.ViewTypeKey,
				Position:         view.Position,
				Definition:       []byte(rewrite(string(view.Definition))),
				CreatedBy:        pgutil.UUID(actor.ID),
				UpdatedBy:        pgutil.UUID(actor.ID),
			}); err != nil {
				return db.Page{}, fmt.Errorf("copy view %q: %w", view.Name, err)
			}
		}
	}

	// Attachment rows of the copied pages: new row ids, same stored blobs,
	// so a copy keeps serving the image even if the original page is gone
	// (specs/api.md §2.4, MD§4). The /api/v1/files/<id>/ links in the
	// copied content were rewritten above.
	for _, ac := range attachmentCopies {
		if _, err := q.CreateAttachmentImported(ctx, db.CreateAttachmentImportedParams{
			ID:         pgutil.UUID(ac.newID),
			PageID:     copies[ac.owner].ID,
			Sha256:     ac.old.Sha256,
			MimeType:   ac.old.MimeType,
			SizeBytes:  ac.old.SizeBytes,
			Filename:   ac.old.Filename,
			StorageKey: ac.old.StorageKey,
			CreatedBy:  pgutil.UUID(actor.ID),
		}); err != nil {
			return db.Page{}, fmt.Errorf("copy attachment: %w", err)
		}
	}

	// Links and tags are re-derived per copy now that every copied page
	// exists: [[…|uuid]] links inside the copy resolve to the new ids, title
	// links resolve as usual, and tag names keep pointing at their tags row.
	for _, copied := range copies {
		parsedProps, _, err := marshalProperties(copied.FrontmatterRaw)
		if err != nil {
			return db.Page{}, err
		}
		if err := s.reconcileLinks(ctx, q, actor, pgutil.FromUUID(copied.ID), pgutil.FromUUID(copied.SpaceID), copied.ContentMd, parsedProps); err != nil {
			return db.Page{}, err
		}
		// Enqueued on exec, so the search job commits with the copy
		// (architecture.md §8 rule 4).
		if _, err := job.Enqueue(ctx, exec, ref.JobKindSearchIndex, searchDoc{PageID: pgutil.FromUUID(copied.ID).String()}, time.Time{}); err != nil {
			return db.Page{}, err
		}
	}
	return rootCopy, nil
}

// pageIDList maps subtree rows to their ids, for the ANY(...) queries.
func pageIDList(subtree []db.DuplicateSubtreeRow) []pgtype.UUID {
	ids := make([]pgtype.UUID, len(subtree))
	for i, page := range subtree {
		ids[i] = page.ID
	}
	return ids
}

// copyTitle is the root copy's title: "<title> (copy)", cut to the title
// limit (specs/api.md §2.4). Subpages keep their titles.
func copyTitle(title string) string {
	out := title + " (copy)"
	if runes := []rune(out); len(runes) > maxTitle {
		out = string(runes[:maxTitle])
	}
	return out
}

// makeRewriter maps old ids to their copies case-insensitively: the same UUID
// written in upper or mixed case is rewritten to its new lowercase form. The
// pairs are (old, new) id strings; ids hold only hex and dashes, so they are
// regex-safe through QuoteMeta.
func makeRewriter(replacements []string) func(string) string {
	if len(replacements) == 0 {
		return identityRewriter
	}
	newByOld := make(map[string]string, len(replacements)/2)
	var patterns []string
	for i := 0; i+1 < len(replacements); i += 2 {
		newByOld[strings.ToLower(replacements[i])] = replacements[i+1]
		patterns = append(patterns, regexp.QuoteMeta(replacements[i]))
	}
	re := regexp.MustCompile(`(?i)(` + strings.Join(patterns, "|") + `)`)
	return func(s string) string {
		return re.ReplaceAllStringFunc(s, func(matched string) string {
			if v, ok := newByOld[strings.ToLower(matched)]; ok {
				return v
			}
			return matched
		})
	}
}

func identityRewriter(s string) string { return s }
