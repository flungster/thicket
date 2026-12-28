package collection

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/database"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/frontmatter"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// NewPropertyPreview is one inferred column in the preview response.
type NewPropertyPreview struct {
	Name string
	Type ref.PropertyType
}

// ImportPreview is what the preview endpoint reports (COL§7): counts over
// the plan's lines, the unclear line numbers and the new columns.
type ImportPreview struct {
	Lines         int
	Matched       int
	Created       int
	Unclear       []int
	ValuesCleared int
	NewProperties []NewPropertyPreview
}

// PreviewImport parses an uploaded CSV and reports what it would do to the
// collection — it saves nothing. The caller caps the upload size before
// calling; a file that cannot be parsed or planned is a validation error.
func (s *Service) PreviewImport(ctx context.Context, actor auth.User, pageID uuid.UUID, doc []byte) (ImportPreview, error) {
	q := db.New(s.pool)
	if _, err := s.loadWritable(ctx, q, actor, pageID); err != nil {
		return ImportPreview{}, err
	}
	schema, existing, err := s.loadImportRows(ctx, q, pageID)
	if err != nil {
		return ImportPreview{}, err
	}
	f, err := parseCSVFile(doc)
	if err != nil {
		return ImportPreview{}, validation.Errors{"file": err.Error()}
	}
	plan, err := buildImportPlan(f, schema, existing, true) // counts matches whatever the import chooses
	if err != nil {
		return ImportPreview{}, validation.Errors{"file": err.Error()}
	}

	preview := ImportPreview{Lines: len(plan.Entries), Unclear: plan.Unclear, ValuesCleared: plan.Cleared}
	for _, entry := range plan.Entries {
		if entry.Matched != nil {
			preview.Matched++
		}
	}
	preview.Created = preview.Lines - preview.Matched
	for _, p := range plan.NewProperties {
		preview.NewProperties = append(preview.NewProperties, NewPropertyPreview{Name: p.Name, Type: p.Type})
	}
	return preview, nil
}

// loadImportRows resolves the collection's schema and its live rows for the
// import plan. A page without a live schema is ErrNotFound: there is no
// collection here to reveal.
func (s *Service) loadImportRows(ctx context.Context, q *db.Queries, pageID uuid.UUID) (Schema, []ExistingRow, error) {
	schemaRow, err := q.GetLiveCollectionSchemaByPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Schema{}, nil, ErrNotFound
		}
		return Schema{}, nil, fmt.Errorf("get schema: %w", err)
	}
	schema, err := ParseSchema(schemaRow.Schema)
	if err != nil {
		return Schema{}, nil, fmt.Errorf("stored schema is invalid: %w", err)
	}
	rowRows, err := q.ListLiveRowsForImport(ctx, pgutil.UUID(pageID))
	if err != nil {
		return Schema{}, nil, fmt.Errorf("list rows: %w", err)
	}
	existing := make([]ExistingRow, 0, len(rowRows))
	for _, row := range rowRows {
		e, err := newExistingRow(row.ID, row.Title, row.Properties)
		if err != nil {
			return Schema{}, nil, err
		}
		existing = append(existing, e)
	}
	return schema, existing, nil
}

func newExistingRow(id pgtype.UUID, title string, properties []byte) (ExistingRow, error) {
	row := ExistingRow{ID: pgutil.FromUUID(id), Title: title, Properties: map[string]any{}}
	if len(properties) > 0 {
		if err := json.Unmarshal(properties, &row.Properties); err != nil {
			return ExistingRow{}, fmt.Errorf("parse properties of %s: %w", row.ID, err)
		}
	}
	return row, nil
}

// importJobPayload is the IMPORT job's payload: the collection, the one
// per-file choice (COL§7: update matching rows, or create all as new), the
// user the import is attributed to and the staged file's name.
type importJobPayload struct {
	CollectionID   string `json:"collectionId"`
	UpdateMatching bool   `json:"updateMatching"`
	UserID         string `json:"userId"`
	File           string `json:"file"`
}

// importReport is what the IMPORT job stores in jobs.result (COL§7): rows
// created and updated, the unclear line numbers and the invalid cells.
type importReport struct {
	Created int           `json:"created"`
	Updated int           `json:"updated"`
	Unclear []int         `json:"unclear"`
	Invalid []InvalidCell `json:"invalid"`
}

// ImportCSV stages the uploaded CSV and enqueues the IMPORT job; the job
// matches and applies the plan when it runs (COL§7). A file that cannot be
// parsed is refused here, before anything is staged.
func (s *Service) ImportCSV(ctx context.Context, actor auth.User, pageID uuid.UUID, doc []byte, updateMatching bool) (uuid.UUID, error) {
	q := db.New(s.pool)
	if _, err := s.loadWritable(ctx, q, actor, pageID); err != nil {
		return uuid.Nil, err
	}
	if _, err := q.GetLiveCollectionSchemaByPage(ctx, pgutil.UUID(pageID)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, ErrNotFound
		}
		return uuid.Nil, fmt.Errorf("get schema: %w", err)
	}
	if _, err := parseCSVFile(doc); err != nil {
		return uuid.Nil, validation.Errors{"file": err.Error()}
	}
	dir := s.importsDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return uuid.Nil, fmt.Errorf("create import dir: %w", err)
	}
	name := uuid.NewString() + ".csv"
	if err := os.WriteFile(filepath.Join(dir, name), doc, 0o600); err != nil {
		return uuid.Nil, fmt.Errorf("stage import file: %w", err)
	}
	row, err := job.EnqueueAs(ctx, s.pool, ref.JobKindImport, importJobPayload{
		CollectionID:   pageID.String(),
		UpdateMatching: updateMatching,
		UserID:         actor.ID.String(),
		File:           name,
	}, time.Time{}, &actor.ID)
	if err != nil {
		return uuid.Nil, err
	}
	return pgutil.FromUUID(row.ID), nil
}

// ImportHandler runs the IMPORT job (COL§7): it reads the staged file,
// matches the lines again, adds the schema's new properties and missing
// option values, then creates or updates the rows — one non-coalesced
// revision per updated row — and returns the report.
func (s *Service) ImportHandler(ctx context.Context, _ *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
	var p importJobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("import payload: %w", err)
	}
	collectionID, err := uuid.Parse(p.CollectionID)
	if err != nil {
		return nil, fmt.Errorf("collection id: %w", err)
	}
	userID, err := uuid.Parse(p.UserID)
	if err != nil {
		return nil, fmt.Errorf("user id: %w", err)
	}
	// One transaction for the whole import: the schema update, every create and
	// update with its revision either commit together or roll back.
	var report importReport
	if err := database.InTx(ctx, s.pool, func(tx pgx.Tx, q *db.Queries) (err error) {
		report, err = s.runImport(ctx, tx, q, collectionID, userID, p)
		return err
	}); err != nil {
		return nil, err
	}
	// Only now: a run that rolled back needs the file for its retry.
	s.removeStagedFile(p.File)
	return json.Marshal(report)
}

// importTarget re-checks who imports into what: the user may have been deleted or
// disabled, or have lost access, since the import was queued. That is final, so
// the staged file goes; any other error keeps it for the retry.
func (s *Service) importTarget(ctx context.Context, tq *db.Queries, collectionID, userID uuid.UUID, file string) (auth.User, db.Page, error) {
	refuse := func(err error) error {
		s.removeStagedFile(file)
		return job.Permanent(job.WithMessage(err, "You no longer have access to this collection."))
	}
	userRow, err := tq.GetUserByID(ctx, pgutil.UUID(userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, db.Page{}, refuse(errors.New("import refused: the user is deleted"))
	}
	if err != nil {
		return auth.User{}, db.Page{}, fmt.Errorf("get user: %w", err)
	}
	if userRow.DisabledAt.Valid {
		return auth.User{}, db.Page{}, refuse(errors.New("import refused: the user is disabled"))
	}
	actor := auth.User{ID: userID, Role: userRow.RoleKey}

	coll, err := s.loadWritable(ctx, tq, actor, collectionID)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) {
		return auth.User{}, db.Page{}, refuse(fmt.Errorf("import refused: %w", err))
	}
	if err != nil {
		return auth.User{}, db.Page{}, fmt.Errorf("check collection access: %w", err)
	}
	return actor, coll, nil
}

// runImport applies the staged file on tx and reports what it did.
func (s *Service) runImport(ctx context.Context, tx pgx.Tx, tq *db.Queries, collectionID, userID uuid.UUID, p importJobPayload) (importReport, error) {
	actor, coll, err := s.importTarget(ctx, tq, collectionID, userID, p.File)
	if err != nil {
		return importReport{}, err
	}
	doc, err := os.ReadFile(filepath.Join(s.importsDir(), p.File))
	if err != nil {
		return importReport{}, fmt.Errorf("read staged file: %w", err)
	}

	schemaRow, err := tq.GetLiveCollectionSchemaByPage(ctx, pgutil.UUID(collectionID))
	if err != nil {
		return importReport{}, fmt.Errorf("get schema: %w", err)
	}
	schema, err := ParseSchema(schemaRow.Schema)
	if err != nil {
		return importReport{}, fmt.Errorf("stored schema is invalid: %w", err)
	}
	rows, err := tq.ListCollectionRows(ctx, pgutil.UUID(collectionID))
	if err != nil {
		return importReport{}, fmt.Errorf("list rows: %w", err)
	}
	byID := map[uuid.UUID]db.Page{}
	existing := make([]ExistingRow, 0, len(rows))
	for _, row := range rows {
		e, err := newExistingRow(row.ID, row.Title, row.Properties)
		if err != nil {
			return importReport{}, err
		}
		existing = append(existing, e)
		byID[e.ID] = row
	}

	f, err := parseCSVFile(doc)
	if err != nil {
		return importReport{}, fmt.Errorf("parse csv: %w", err)
	}
	plan, err := buildImportPlan(f, schema, existing, p.UpdateMatching) // copies keep equal values
	if err != nil {
		return importReport{}, fmt.Errorf("plan import: %w", err)
	}

	if err := s.applyImportSchema(ctx, tq, collectionID, userID, schemaRow.Version, &schema, &plan); err != nil {
		return importReport{}, err
	}

	report := importReport{Unclear: []int{}, Invalid: []InvalidCell{}}
	if plan.Unclear != nil { // lists in the report are [], never null (COL§7)
		report.Unclear = plan.Unclear
	}
	for _, entry := range plan.Entries {
		report.Invalid = append(report.Invalid, entry.Invalid...)
		if entry.Matched == nil || !p.UpdateMatching {
			if err := s.createImportRow(ctx, tx, actor, coll, entry); err != nil {
				return importReport{}, err
			}
			report.Created++
			continue
		}
		updated, err := s.applyImportUpdate(ctx, tx, byID[entry.Matched.ID], entry, actor)
		if err != nil {
			return importReport{}, err
		}
		if updated {
			report.Updated++
		}
	}
	return report, nil
}

// removeStagedFile deletes one staged CSV; a failure is logged, never fatal —
// it cannot undo a commit or restore authorization.
func (s *Service) removeStagedFile(name string) {
	if err := os.Remove(filepath.Join(s.importsDir(), name)); err != nil && !os.IsNotExist(err) {
		slog.Error("remove staged import file", "file", name, "err", err)
	}
}

// applyImportSchema adds the plan's new properties and the option values its
// cells use that the schema does not know yet (COL§7), storing the schema only
// when something changed — with the version read when this job loaded it, so a
// concurrent edit still fails the write.
func (s *Service) applyImportSchema(ctx context.Context, q *db.Queries, collectionID, userID uuid.UUID, version int32, schema *Schema, plan *ImportPlan) error {
	byKey := map[string]*Property{}
	for i := range schema.Properties {
		p := &schema.Properties[i]
		byKey[p.Key] = p
	}

	// Option values the cells use but the schema does not know (COL§7).
	optionsChanged := false
	for _, entry := range plan.Entries {
		for _, col := range plan.Columns {
			if col.Role != columnExisting || !isOptionType(col.Prop.Type) {
				continue
			}
			v, ok := entry.Set[col.Prop.Key]
			if !ok {
				continue
			}
			target := byKey[col.Prop.Key]
			if target == nil {
				continue
			}
			for _, value := range valueStrings(v) {
				if !hasOption(*target, value) && canBeOption(col.Prop.Key, value) {
					target.Options = append(target.Options, Option{Value: value, Color: ref.OptionColorGray})
					optionsChanged = true
				}
			}
		}
	}

	// The unknown columns become new properties.
	added := 0
	for _, p := range plan.NewProperties {
		if _, exists := byKey[p.Key]; exists {
			continue
		}
		schema.Properties = append(schema.Properties, p)
		added++
	}
	if added == 0 && !optionsChanged {
		return nil
	}
	if err := Validate(schema); err != nil {
		return fmt.Errorf("imported schema is invalid: %w", err)
	}
	stored, err := json.Marshal(schema)
	if err != nil {
		return fmt.Errorf("encode schema: %w", err)
	}
	// version is the one this job read, so a schema edit made meanwhile fails the
	// write.
	n, err := q.UpdateCollectionSchema(ctx, db.UpdateCollectionSchemaParams{
		PageID:    pgutil.UUID(collectionID),
		Schema:    stored,
		UpdatedBy: pgutil.UUID(userID),
		Version:   version,
	})
	if err != nil {
		return fmt.Errorf("update schema: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("schema changed while the import ran")
	}
	return nil
}

// createImportRow inserts one new row: a child page of the collection whose
// front-matter carries the plan's values (COL§7).
func (s *Service) createImportRow(ctx context.Context, exec db.DBTX, actor auth.User, coll db.Page, entry planEntry) error {
	fm := ""
	if len(entry.Set) > 0 {
		built, err := frontmatter.Patch("", entry.Set, nil)
		if err != nil {
			return fmt.Errorf("front-matter for line %d: %w", entry.Line, err) // the title stays out of logs.
		}
		fm = built
	}
	parentID := pgutil.FromUUID(coll.ID)
	_, err := s.pages.CreateInTx(ctx, exec, actor, page.CreateInput{
		SpaceID:        pgutil.FromUUID(coll.SpaceID),
		ParentID:       &parentID,
		Title:          entry.Title,
		FrontmatterRaw: fm,
	})
	if err != nil {
		return fmt.Errorf("create imported row at line %d: %w", entry.Line, err)
	}
	return nil
}

// applyImportUpdate writes one matched row (COL§7): missing columns and blank
// titles leave the row alone, a blank cell unsets its stored value. The write
// goes through the page save path — versioned, reconciled and job-queued on the
// import's transaction  — with the row's own non-coalesced revision.
func (s *Service) applyImportUpdate(ctx context.Context, exec db.DBTX, row db.Page, entry planEntry, actor auth.User) (bool, error) {
	stored := map[string]any{}
	if len(row.Properties) > 0 {
		if err := json.Unmarshal(row.Properties, &stored); err != nil {
			return false, fmt.Errorf("parse properties of %s: %w", row.ID, err)
		}
	}
	candidate := make(map[string]any, len(stored)+len(entry.Set))
	for k, v := range stored {
		candidate[k] = v
	}
	for k, v := range entry.Set {
		candidate[k] = v
	}
	for _, k := range entry.Unset {
		delete(candidate, k)
	}
	propsChanged := !sameJSON(stored, candidate)
	titleChanged := entry.Title != "" && entry.Title != row.Title
	if !propsChanged && !titleChanged {
		return false, nil // re-importing an export changes nothing
	}

	title := row.Title
	if titleChanged {
		title = entry.Title
	}
	if err := s.pages.WriteRow(ctx, exec, row, actor, page.RowWrite{
		Title: title, Set: entry.Set, Unset: entry.Unset, Revision: true,
	}); err != nil {
		return false, fmt.Errorf("update imported row %s: %w", pgutil.FromUUID(row.ID), err)
	}
	return true, nil
}

// sameJSON reports whether two property maps marshal to the same JSON: the
// no-change test of an update (an export re-imported is byte-equal).
func sameJSON(a, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	ab, err := json.Marshal(a)
	if err != nil {
		return false
	}
	bb, err := json.Marshal(b)
	if err != nil {
		return false
	}
	return bytes.Equal(ab, bb)
}
