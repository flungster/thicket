// csvimport.go — the CSV import core (specs/collections.md §7): parsing the
// uploaded file, planning its columns (header → property, the Title column,
// unknown columns as new properties with an inferred type), coercing cells
// to stored values and matching lines to existing rows. Pure functions
// only — the preview endpoint (M5-T10b-2) and the IMPORT job (M5-T10b-3)
// drive it; nothing here touches the database.

package collection

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// maxCSVRows is the import's line cap (COL§7).
const maxCSVRows = 50_000

// csvBOM is the UTF-8 byte-order mark; files may carry it (COL§7).
var csvBOM = []byte{0xEF, 0xBB, 0xBF}

// csvFile is a parsed CSV document: the header row and the data lines.
type csvFile struct {
	headers []string
	records [][]string
}

// parseCSVFile parses an uploaded CSV (COL§7): the BOM is allowed, ragged
// lines are tolerated (missing cells read as empty), and a file over
// maxCSVRows data lines is refused.
func parseCSVFile(doc []byte) (csvFile, error) {
	text := strings.TrimPrefix(string(doc), string(csvBOM))
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil {
		return csvFile{}, fmt.Errorf("parse csv: %w", err)
	}
	if len(records) == 0 {
		return csvFile{}, fmt.Errorf("the file is empty")
	}
	if len(records) > maxCSVRows+1 {
		return csvFile{}, fmt.Errorf("the file has more than %d lines", maxCSVRows)
	}
	return csvFile{headers: records[0], records: records[1:]}, nil
}

// cell returns the record's cell at index i, "" when the line is short.
func (f csvFile) cell(record []string, i int) string {
	if i < 0 || i >= len(record) {
		return ""
	}
	return record[i]
}

// --- column inference (COL§7) ---

// inferredColumn is a new property inferred from one CSV column. Options
// carry the column's distinct values for the select-ish types; the planner
// derives the property key.
type inferredColumn struct {
	Name    string
	Type    ref.PropertyType
	Options []Option
	Format  *string
}

// numberIntegerFormat is the NUMBER format hint for all-integer columns.
var numberIntegerFormat = "INTEGER"

// csvDateFormats are the two date shapes an import accepts (COL§7): the ISO
// date and "Month D, YYYY". Both normalize to YYYY-MM-DD.
var csvDateFormats = []string{"2006-01-02", "January 2, 2006", "Jan 2, 2006"}

// inferColumn infers a column's property type over all its non-empty
// values (COL§7): the checkbox/number/date/URL ladder, then the select
// thresholds, then text. A column named `tags` is always MULTI_SELECT; a
// column named `Status` with at most 10 distinct values is STATUS.
func inferColumn(header string, values []string) inferredColumn {
	col := inferredColumn{Name: header, Type: ref.PropertyTypeText}
	if len(values) == 0 {
		return col
	}
	distinct := distinctValues(values)

	if strings.EqualFold(header, "tags") {
		col.Type = ref.PropertyTypeMultiSelect
		col.Options = tagOptions(values)
		return col
	}
	if allBoolish(values) {
		col.Type = ref.PropertyTypeCheckbox
		return col
	}
	if type_, ok := numberFormat(values); ok {
		col.Type = ref.PropertyTypeNumber
		col.Format = type_
		return col
	}
	if allDates(values) {
		col.Type = ref.PropertyTypeDate
		return col
	}
	if allURLs(values) {
		col.Type = ref.PropertyTypeUrl
		return col
	}
	hasSeparator := slices.ContainsFunc(values, func(v string) bool {
		return strings.Contains(v, ", ")
	})
	// The named-column special cases (COL§7) sit at the select decision.
	if strings.EqualFold(header, "status") && len(distinct) <= 10 {
		col.Type = ref.PropertyTypeStatus
		col.Options = plainOptions(distinct)
		return col
	}
	if len(distinct) <= 20 {
		if hasSeparator {
			col.Type = ref.PropertyTypeMultiSelect
		} else {
			col.Type = ref.PropertyTypeSelect
		}
		col.Options = plainOptions(distinct)
		return col
	}
	return col
}

// distinctValues lists the non-empty values in order of first appearance.
func distinctValues(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func plainOptions(values []string) []Option {
	out := make([]Option, 0, len(values))
	for _, v := range values {
		out = append(out, Option{Value: v, Color: ref.OptionColorGray})
	}
	return out
}

// tagOptionPattern is a valid tag name (COL§2): no whitespace, `,` or `#`,
// at most 64 characters.
var tagOptionPattern = regexp.MustCompile(`^[^ \t,#]{1,64}$`)

// tagOptions lists the valid tag names among the column's values.
func tagOptions(values []string) []Option {
	out := []Option{}
	for _, v := range distinctValues(values) {
		if tagOptionPattern.MatchString(v) {
			out = append(out, Option{Value: v, Color: ref.OptionColorGray})
		}
	}
	return out
}

func allBoolish(values []string) bool {
	for _, v := range values {
		switch strings.ToLower(v) {
		case "true", "false", "yes", "no":
		default:
			return false
		}
	}
	return true
}

// numberFormat reports the NUMBER format for an all-number column: INTEGER
// when every value is an integer literal, nil otherwise.
func numberFormat(values []string) (*string, bool) {
	allInt := true
	for _, v := range values {
		if _, err := strconv.ParseInt(v, 10, 64); err != nil {
			allInt = false
			if _, err := strconv.ParseFloat(v, 64); err != nil {
				return nil, false
			}
		}
	}
	if allInt {
		return &numberIntegerFormat, true
	}
	return nil, true
}

func allDates(values []string) bool {
	for _, v := range values {
		if _, ok := parseCSVDate(v); !ok {
			return false
		}
	}
	return true
}

// parseCSVDate parses an import date and normalizes it to YYYY-MM-DD.
func parseCSVDate(v string) (string, bool) {
	for _, format := range csvDateFormats {
		if t, err := time.Parse(format, v); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

func allURLs(values []string) bool {
	for _, v := range values {
		if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
			return false
		}
		if _, err := time.Parse(time.RFC3339, v); err == nil {
			return false // a date, not a URL, if it parses as one
		}
	}
	return true
}

// --- cell coercion ---

// coerceCell converts one cell to the value a property stores for a column
// type. An empty cell is nil (blank unsets, COL§7). ok is false when the
// cell does not fit its type (COL§7): the caller stores the text as-is and
// lists it in the report.
func coerceCell(typ ref.PropertyType, cell string) (value any, ok bool) {
	if cell == "" {
		return nil, true
	}
	switch typ {
	case ref.PropertyTypeCheckbox:
		switch strings.ToLower(cell) {
		case "true", "yes":
			return true, true
		case "false", "no":
			return false, true
		}
		return cell, false
	case ref.PropertyTypeNumber:
		if n, err := strconv.ParseFloat(cell, 64); err == nil {
			return json.Number(strconv.FormatFloat(n, 'f', -1, 64)), true
		}
		return cell, false
	case ref.PropertyTypeDate:
		if d, ok := parseCSVDate(cell); ok {
			return d, true
		}
		return cell, false
	case ref.PropertyTypeMultiSelect:
		// A multi-value cell splits on ", " (the export's join); one value
		// stores as a string, several as a list (COL§2).
		parts := []string{}
		for _, part := range strings.Split(cell, ", ") {
			if part = strings.TrimSpace(part); part != "" {
				parts = append(parts, part)
			}
		}
		switch len(parts) {
		case 0:
			return nil, true
		case 1:
			return parts[0], true
		default:
			list := make([]any, len(parts))
			for i, p := range parts {
				list[i] = p
			}
			return list, true
		}
	default:
		// TEXT, URL, SELECT, STATUS, PERSON and PAGE_LINK store strings as
		// they are; unknown option values stay valid (COL§2.1).
		return cell, true
	}
}

// --- the import plan ---

// ExistingRow is a live row of the collection, for import matching (COL§7).
type ExistingRow struct {
	ID         uuid.UUID
	Title      string
	Properties map[string]any
}

// planColumn is one CSV column's role in the import. NewKey is the derived
// key of a new property; Prop is the matched existing property.
type planColumn struct {
	Header      string
	IsThicketID bool            // thicket_id matches rows; never a property
	IsTitle     bool            // feeds the row's title
	Prop        *Property       // a matched existing schema property
	NewProp     *inferredColumn // an unknown column: a new property
	NewKey      string
}

// InvalidCell is a cell that does not fit its column's type (COL§7): its
// text is stored as-is and listed in the report.
type InvalidCell struct {
	Line   int
	Column string
	Value  string
}

// planEntry is one file line. Matched nil means the line becomes a new row.
type planEntry struct {
	Line    int
	Title   string
	Matched *ExistingRow
	Set     map[string]any // property key → stored value
	Unset   []string       // keys a blank cell clears on a matched row
	Invalid []InvalidCell
}

// ImportPlan is what one CSV file would do to a collection: every line's
// match and stored values, the new properties, and the ambiguous lines.
type ImportPlan struct {
	Columns         []planColumn
	TitleIndex      int // -1 when the file has no title column
	ThicketIDIndex  int // -1 when the file has none
	Entries         []planEntry
	NewProperties   []inferredColumn
	NewPropertyKeys []string // parallel to NewProperties
	Unclear         []int    // line numbers whose match was unclear
	Cleared         int      // values blank cells would clear
}

// importKeyPattern strips a header down to schema-key characters (COL§2).
var importKeyPattern = regexp.MustCompile(`[^a-z0-9_]+`)

// deriveImportKey turns a column header into a schema key the way the client
// derives one (COL§2): lowercase, anything else becomes `_`, `_2`/`_3` on a
// clash, `property` when nothing usable is left; `title` and `thicket` are
// avoided like any taken key.
func deriveImportKey(name string, taken map[string]bool) string {
	base := strings.Trim(importKeyPattern.ReplaceAllString(strings.ToLower(name), "_"), "_")
	if len(base) > 64 {
		base = base[:64]
	}
	if base == "" {
		base = "property"
	}
	if !taken[base] && base != "title" && base != "thicket" {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s_%d", base, i)
		if len(candidate) > 64 {
			candidate = candidate[:64]
		}
		if !taken[candidate] {
			return candidate
		}
	}
}

// buildImportPlan turns a parsed file into the plan for one collection: the
// column roles, the inferred new properties, every line's match and stored
// values (COL§7). existing carries the collection's live rows; the plan is
// pure, so the preview endpoint and the import job share this code.
func buildImportPlan(f csvFile, schema Schema, existing []ExistingRow) (ImportPlan, error) {
	if len(f.headers) == 0 {
		return ImportPlan{}, fmt.Errorf("the file has no header row")
	}
	byName := map[string]Property{}
	for _, p := range schema.Properties {
		byName[strings.ToLower(p.Name)] = p
	}

	// Column roles: thicket_id, the Title header, matched properties. The
	// Title fallback and the inference of unknown columns follow.
	cols := make([]planColumn, len(f.headers))
	titleIndex, thicketIDIndex := -1, -1
	for i, header := range f.headers {
		lower := strings.ToLower(strings.TrimSpace(header))
		switch {
		case lower == "thicket_id":
			cols[i].IsThicketID = true
			thicketIDIndex = i
		case titleIndex == -1 && lower == "title":
			cols[i].IsTitle = true
			titleIndex = i
		default:
			if p, ok := byName[lower]; ok {
				cols[i].Prop = &p
			}
			cols[i].Header = header
		}
	}
	if titleIndex == -1 {
		// The first column that matches no property feeds the title (COL§7);
		// thicket_id is not a candidate.
		for i := range cols {
			if cols[i].Prop == nil && !cols[i].IsThicketID {
				cols[i].IsTitle = true
				titleIndex = i
				break
			}
		}
	}

	// Infer the unknown columns over all their non-empty values, then derive
	// their keys in file order so two new columns cannot clash.
	taken := map[string]bool{"title": true, "thicket": true}
	for _, p := range schema.Properties {
		taken[p.Key] = true
	}
	plan := ImportPlan{Columns: cols, TitleIndex: titleIndex, ThicketIDIndex: thicketIDIndex}
	for i := range cols {
		if cols[i].Prop != nil || cols[i].IsTitle || cols[i].IsThicketID {
			continue
		}
		values := []string{}
		for _, rec := range f.records {
			if cell := f.cell(rec, i); cell != "" {
				values = append(values, cell)
			}
		}
		inferred := inferColumn(cols[i].Header, values)
		name := strings.TrimSpace(inferred.Name)
		if len(name) > 100 {
			name = name[:100]
		}
		if name == "" {
			name = "Property"
		}
		inferred.Name = name
		cols[i].NewProp = &inferred
		cols[i].NewKey = deriveImportKey(cols[i].Header, taken)
		taken[cols[i].NewKey] = true
		plan.NewProperties = append(plan.NewProperties, inferred)
		plan.NewPropertyKeys = append(plan.NewPropertyKeys, cols[i].NewKey)
	}

	// Match indexes over the existing rows.
	byID := map[uuid.UUID]*ExistingRow{}
	byTitle := map[string][]*ExistingRow{}
	for i := range existing {
		row := &existing[i]
		byID[row.ID] = row
		if row.Title != "" {
			lower := strings.ToLower(row.Title)
			byTitle[lower] = append(byTitle[lower], row)
		}
	}

	// Match pass: thicket_id first, then a unique title; a row two lines
	// claim makes both lines unclear (COL§7).
	type rawEntry struct {
		rec       []string
		title     string
		thicketID *uuid.UUID
		matched   *ExistingRow
	}
	rawl := make([]rawEntry, 0, len(f.records))
	for _, rec := range f.records {
		var e rawEntry
		e.rec = rec
		if titleIndex >= 0 {
			e.title = f.cell(rec, titleIndex)
		}
		if thicketIDIndex >= 0 {
			if id, err := uuid.Parse(strings.TrimSpace(f.cell(rec, thicketIDIndex))); err == nil {
				e.thicketID = &id
			}
		}
		rawl = append(rawl, e)
	}
	claimed := map[uuid.UUID]int{} // row id → first line that matched it
	for i := range rawl {
		e := &rawl[i]
		line := i + 1
		if e.thicketID != nil {
			if row, ok := byID[*e.thicketID]; ok {
				e.matched = row
			}
		}
		if e.matched == nil && e.title != "" {
			rows := byTitle[strings.ToLower(e.title)]
			switch len(rows) {
			case 1:
				e.matched = rows[0]
			case 0:
				// A title nothing has is simply a new row, not unclear.
			default:
				// An ambiguous title: the line becomes a new row and is
				// listed as unclear (COL§7).
				plan.Unclear = append(plan.Unclear, line)
			}
		}
		if e.matched == nil {
			continue
		}
		if first, ok := claimed[e.matched.ID]; ok {
			plan.Unclear = append(plan.Unclear, first, line)
			e.matched = nil
			rawl[first-1].matched = nil
			continue
		}
		claimed[e.matched.ID] = line
	}
	slices.Sort(plan.Unclear)

	// Value pass: coerce every cell, count what blank cells would clear.
	for i := range rawl {
		e := &rawl[i]
		line := i + 1
		entry := planEntry{Line: line, Title: e.title, Matched: e.matched, Set: map[string]any{}}
		for colIndex, col := range cols {
			if col.IsTitle || col.IsThicketID {
				continue
			}
			cell := f.cell(e.rec, colIndex)
			var key string
			var typ ref.PropertyType
			var header string
			if col.Prop != nil {
				key, typ, header = col.Prop.Key, col.Prop.Type, col.Prop.Name
			} else {
				key, typ, header = col.NewKey, col.NewProp.Type, col.Header
			}
			value, ok := coerceCell(typ, cell)
			switch {
			case cell == "":
				// A blank cell unsets a value the row has (COL§7); missing
				// columns never touch anything.
				if e.matched != nil && hasStoredValue(e.matched, key) {
					entry.Unset = append(entry.Unset, key)
					plan.Cleared++
				}
			case !ok:
				// Does not fit its type: stored as text and reported (COL§7).
				entry.Set[key] = cell
				entry.Invalid = append(entry.Invalid, InvalidCell{Line: line, Column: header, Value: cell})
			default:
				entry.Set[key] = value
			}
		}
		plan.Entries = append(plan.Entries, entry)
	}
	return plan, nil
}

// hasStoredValue reports whether a row stores a non-nil value for key.
func hasStoredValue(row *ExistingRow, key string) bool {
	v, ok := row.Properties[key]
	return ok && v != nil
}

// --- the preview endpoint ---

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
	schemaRow, err := q.GetLiveCollectionSchemaByPage(ctx, pgutil.UUID(pageID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ImportPreview{}, ErrNotFound
		}
		return ImportPreview{}, fmt.Errorf("get schema: %w", err)
	}
	schema, err := ParseSchema(schemaRow.Schema)
	if err != nil {
		return ImportPreview{}, fmt.Errorf("stored schema is invalid: %w", err)
	}

	rowRows, err := q.ListLiveRowsForImport(ctx, pgutil.UUID(pageID))
	if err != nil {
		return ImportPreview{}, fmt.Errorf("list rows: %w", err)
	}
	existing := make([]ExistingRow, 0, len(rowRows))
	for _, row := range rowRows {
		props := map[string]any{}
		if len(row.Properties) > 0 {
			if err := json.Unmarshal(row.Properties, &props); err != nil {
				return ImportPreview{}, fmt.Errorf("parse properties: %w", err)
			}
		}
		existing = append(existing, ExistingRow{
			ID:         pgutil.FromUUID(row.ID),
			Title:      row.Title,
			Properties: props,
		})
	}

	f, err := parseCSVFile(doc)
	if err != nil {
		return ImportPreview{}, validation.Errors{"file": err.Error()}
	}
	plan, err := buildImportPlan(f, schema, existing)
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
