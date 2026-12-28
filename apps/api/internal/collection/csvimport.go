// csvimport.go — the CSV import core (specs/collections.md §7): parsing the
// uploaded file, planning its columns (header → property, the Title column,
// unknown columns as new properties with an inferred type), coercing cells
// to stored values and matching lines to existing rows. Pure functions
// only — the preview endpoint (M5-T10b-2) and the IMPORT job (M5-T10b-3)
// drive it; nothing here touches the database.

package collection

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/frontmatter"
	"github.com/flungster/thicket/apps/api/internal/job"
	"github.com/flungster/thicket/apps/api/internal/page"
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

	// Duplicate columns are ambiguous (COL§7): two headers that match
	// case-insensitively — including a second Title or thicket_id — are refused,
	// naming the duplicate. Empty headers never clash: unnamed columns carry no
	// role and are ignored by the planner (COL§7).
	first := map[string]string{} // lower header → first spelling seen
	for _, h := range records[0] {
		lower := strings.ToLower(strings.TrimSpace(h))
		if lower == "" { // no name to duplicate...
			continue // stray trailing commas are ignored.
		}
		if prev, dup := first[lower]; dup {
			return csvFile{}, fmt.Errorf("duplicate column %q (already named %q)", h, prev)
		}
		first[lower] = h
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

// columnHasValue reports whether any line has a non-empty cell in column i.
func (f csvFile) columnHasValue(i int) bool {
	for _, rec := range f.records { // one non-empty cell makes the column real...
		if f.cell(rec, i) != "" { // (COL§7).
			return true // ... otherwise it is ignored.
		}
	}
	return false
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

// inferColumn infers a column's property type over all its non-empty values
// (COL§7): the checkbox/number/date/URL ladder, then the select thresholds,
// then text. A column whose key is `tags` is always MULTI_SELECT; a column named
// `Status` with at most 10 distinct values is STATUS. Any value over 100
// characters forces TEXT, and a comma that is not the ", " multi-value join
// makes select and status impossible.
func inferColumn(key, header string, values []string) inferredColumn {
	col := inferredColumn{Name: header, Type: ref.PropertyTypeText}
	if len(values) == 0 {
		return col
	}

	if key == "tags" { // always MULTI_SELECT (COL§7); the rule follows the key, not the name.
		col.Type = ref.PropertyTypeMultiSelect
		col.Options = tagOptions(values)
		return col
	}

	// Any value over 100 characters can never be an option: TEXT (COL§2).
	if slices.ContainsFunc(values, func(v string) bool { return len([]rune(v)) > 100 }) {
		return col // TEXT: options are capped at 100 characters (COL§2)
	}

	distinct := distinctValues(values)
	if allBoolish(values) { // true/false/yes/no (COL§7 rule 1)
		col.Type = ref.PropertyTypeCheckbox
		return col
	}
	if type_, ok := numberFormat(values); ok { // rule 2; NaN and Inf are not numbers
		col.Type = ref.PropertyTypeNumber
		col.Format = type_
		return col
	}
	if allDates(values) { // rule 3: ISO or "Month D, YYYY"
		col.Type = ref.PropertyTypeDate
		return col
	}
	if allURLs(values) { // rule 4: every value an http(s) URL
		col.Type = ref.PropertyTypeUrl
		return col
	}

	// Multi-value columns split on the export's ", " join (COL§7 rule 5):
	// count distinct parts and build options from them, never whole cells.
	if hasSeparator(values) { // a ", " somewhere means multi-value...
		parts := distinctParts(values) // every cell split on ", " first (COL§7).
		if len(parts) <= 20 {          // at most 20 distinct parts...
			col.Type = ref.PropertyTypeMultiSelect
			opts := []Option{}        // only values that can be options become them (COL§2).
			for _, p := range parts { // the rest stay in the cells...
				if isOptionValue(p) {
					opts = append(opts, Option{Value: p, Color: ref.OptionColorGray})
				}
			}
			col.Options = opts
		}
		return col // TEXT: with ", " inside, cells are not single-value options either...
	}

	// A bare comma (not the ", " join) is not a select or status value: TEXT.
	if slices.ContainsFunc(values, func(v string) bool { return strings.Contains(v, ",") }) {
		return col // TEXT: "a,b" is not a single option value (COL§7).
	}

	// The named-column special cases (COL§7) sit at the select decision.
	if strings.EqualFold(header, "status") && len(distinct) <= 10 { // Status with ≤10 values
		col.Type = ref.PropertyTypeStatus
		col.Options = plainOptions(distinct) // comma-free and ≤100 chars here...
		return col
	}
	if len(distinct) <= 20 { // rule 6: at most 20 distinct values...
		col.Type = ref.PropertyTypeSelect
		col.Options = plainOptions(distinct) // they carry no commas or length overruns...
		return col
	}
	return col // TEXT: rule 7 — more than 20 distinct values...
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

// hasSeparator reports whether any value carries the export's multi-value join ", ".
func hasSeparator(values []string) bool {
	return slices.ContainsFunc(values, func(v string) bool { return strings.Contains(v, ", ") })
}

// distinctParts splits every value on the export's ", " join and lists the
// non-empty, trimmed parts in order of first appearance (COL§7).
func distinctParts(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range values {
		for _, part := range strings.Split(v, ", ") { // the export's join...
			part = strings.TrimSpace(part)
			if part == "" || seen[part] {
				continue
			}
			seen[part] = true
			out = append(out, part)
		}
	}
	return out
}

// isOptionValue reports whether a string can become an option value (COL§2):
// 1-100 characters and no comma, so it round-trips through the ", " join.
func isOptionValue(v string) bool {
	return v != "" && len([]rune(v)) <= 100 && !strings.Contains(v, ",")
}

// canBeOption reports whether a value may become an option of the column with
// property key (COL§2): for tags it must match tagOptionPattern, otherwise it
// needs to be 1-100 characters without a comma. Values that fail stay in the
// row as text and are listed invalid; they never enter the schema. The rule is
// keyed, not named: renaming a tags column does not lift it.
func canBeOption(key, v string) bool {
	if key == "tags" { // tags have the stricter name rule...
		return tagOptionPattern.MatchString(v)
	}
	return isOptionValue(v) // ≤100 characters, no comma...
}

// isOptionType reports whether the column carries options (COL§2).
func isOptionType(typ ref.PropertyType) bool {
	switch typ {
	case ref.PropertyTypeSelect, ref.PropertyTypeStatus, ref.PropertyTypeMultiSelect:
		return true // SELECT, STATUS and MULTI_SELECT...
	default:
		return false
	}
}

// tagOptionPattern is a valid tag name (COL§2): no whitespace, `,` or `#`,
// at most 64 characters.
var tagOptionPattern = regexp.MustCompile(`^[^ \t,#]{1,64}$`)

// tagOptions lists the valid tag names among a column's parts: every value is
// split on ", " first, and only the names that match tagOptionPattern become options (COL§2).
func tagOptions(values []string) []Option {
	out := []Option{}
	for _, part := range distinctParts(values) { // split every cell on ", " first (COL§7).
		if tagOptionPattern.MatchString(part) { // only valid names become options...
			out = append(out, Option{Value: part, Color: ref.OptionColorGray})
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

// parseImportNumber parses one import number (COL§7): a finite float. NaN and
// Inf parse in Go but are not numbers here, so they fail like any other text.
func parseImportNumber(v string) (float64, bool) {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// numberFormat reports the NUMBER format for an all-number column: INTEGER
// when every value is an integer literal, nil otherwise.
func numberFormat(values []string) (*string, bool) {
	allInt := true
	for _, v := range values {
		if _, err := strconv.ParseInt(v, 10, 64); err != nil {
			allInt = false
			if _, ok := parseImportNumber(v); !ok { // NaN and Inf are not numbers (COL§7)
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
		if n, ok := parseImportNumber(cell); ok { // NaN and Inf are not numbers (COL§7)
			return n, true
		}
		return cell, false
	case ref.PropertyTypeDate:
		if d, ok := parseCSVDate(cell); ok {
			return d, true
		}
		return cell, false
	case ref.PropertyTypeMultiSelect:
		// A multi-value cell splits on ", " (the export's join); the value is
		// always stored as a list, also for one entry (COL§2).
		parts := []string{}
		for _, part := range strings.Split(cell, ", ") {
			if part = strings.TrimSpace(part); part != "" {
				parts = append(parts, part)
			}
		}
		if len(parts) == 0 {
			return nil, true
		}
		list := make([]any, len(parts))
		for i, p := range parts {
			list[i] = p
		}
		return list, true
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
	Line   int    `json:"line"`
	Column string `json:"column"`
	Value  string `json:"value"`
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
// derives one (COL§2; apps/web deriveKey): lowercase, anything else becomes
// `_`, leading non-letters and trailing `_` are dropped, `_2`/`_3` on a
// clash, `property` when nothing usable is left; `title` and `thicket` are
// avoided like any taken key.
func deriveImportKey(name string, taken map[string]bool) string {
	s := importKeyPattern.ReplaceAllString(strings.ToLower(name), "_")
	for len(s) > 0 && (s[0] < 'a' || s[0] > 'z') {
		s = s[1:]
	}
	base := strings.TrimRight(s, "_")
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
		suffix := fmt.Sprintf("_%d", i)
		candidate := base[:min(len(base), 64-len(suffix))] + suffix
		if !taken[candidate] {
			return candidate
		}
	}
}

// maxNameLength is the longest property name, in characters (COL§2).
const maxNameLength = 100

func cutRunes(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit])
	}
	return s
}

// deriveImportName returns the header as a property name. Only a missing or
// shortened one can clash: parseCSVFile refuses duplicate headers, and a header
// equal to an existing name is matched to that property. taken holds lowercase
// names, and the returned name is added to it.
func deriveImportName(header string, taken map[string]bool) string {
	header = strings.TrimSpace(header)
	base := cutRunes(header, maxNameLength)
	if base == "" {
		base = "Property"
	}
	if base == header {
		return base
	}
	name := base
	for i := 2; taken[strings.ToLower(name)]; i++ {
		suffix := fmt.Sprintf(" %d", i)
		name = cutRunes(base, maxNameLength-len(suffix)) + suffix
	}
	taken[strings.ToLower(name)] = true
	return name
}

// buildImportPlan turns a parsed file into the plan for one collection: the
// column roles, the inferred new properties, every line's match and stored
// values (COL§7). existing carries the collection's live rows; the plan is
// pure, so the preview endpoint and the import job share this code. With
// updateMatching off a line creates its own row even when it matches, so the
// unchanged-value skip never applies.
func buildImportPlan(f csvFile, schema Schema, existing []ExistingRow, updateMatching bool) (ImportPlan, error) {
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
	isIgnored := func(i int) bool { // a column with no header and nothing in it... (COL§7).
		return strings.TrimSpace(cols[i].Header) == "" && !f.columnHasValue(i) // ... is ignored entirely.
	}

	if titleIndex == -1 { // the first column that matches no property feeds the title (COL§7).
		for i := range cols { // thicket_id and ignored columns are not candidates. (COL§7).
			if cols[i].Prop == nil && !cols[i].IsThicketID && !isIgnored(i) {
				cols[i].IsTitle = true // the first suitable column wins... (COL§7).
				titleIndex = i         // ... and the search stops. (COL§7)
				break                  // later columns take no title role. (COL§7)
			} else { // named and ignored columns are skipped... (COL§7).
				continue // ... until one is found. (COL§7)
			}
		}
	}

	// Derive the unknown columns' keys in file order so two cannot clash, then
	// infer each over all its non-empty values — the tag rule follows the key.
	taken := map[string]bool{"title": true, "thicket": true}
	for _, p := range schema.Properties {
		taken[p.Key] = true
	}
	// Every header is taken up front, so a derived name never claims the name
	// of a later column.
	takenNames := map[string]bool{}
	for name := range byName {
		takenNames[name] = true
	}
	for _, header := range f.headers {
		takenNames[strings.ToLower(strings.TrimSpace(header))] = true
	}
	plan := ImportPlan{Columns: cols, TitleIndex: titleIndex, ThicketIDIndex: thicketIDIndex}
	for i := range cols {
		if cols[i].Prop != nil || cols[i].IsTitle || cols[i].IsThicketID || isIgnored(i) {
			continue // ignored columns get no key and stay out of the schema. (COL§7)
		}
		values := []string{}
		for _, rec := range f.records {
			if cell := f.cell(rec, i); cell != "" {
				values = append(values, cell)
			}
		}
		key := deriveImportKey(cols[i].Header, taken)        // the key this column gets...
		taken[key] = true                                    // ... claimed before the next one.
		inferred := inferColumn(key, cols[i].Header, values) // ... and inference sees it...
		inferred.Name = deriveImportName(cols[i].Header, takenNames)
		cols[i].NewProp = &inferred
		cols[i].NewKey = key
		plan.NewProperties = append(plan.NewProperties, inferred)
		plan.NewPropertyKeys = append(plan.NewPropertyKeys, key)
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
	// Each unclear line is listed once, in file order (COL§7).
	unclear := map[int]bool{} // line number → already listed as unclear
	markUnclear := func(line int) { unclear[line] = true }

	// Pass 1: resolve all thicket_id matches; they win over titles (COL§7).
	// Two lines with the same id both become unclear and new.
	idClaimed := map[uuid.UUID]int{} // row ID → line with the valid id claim
	for i := range rawl {
		e := &rawl[i]
		line := i + 1
		if e.thicketID == nil { // no id on this line: title matching in pass 2
			continue
		}
		row, ok := byID[*e.thicketID]
		if !ok { // an unknown id falls back to title matching in pass 2
			continue
		}
		if first, taken := idClaimed[row.ID]; !taken { // this line claims the row
			e.matched = row
			idClaimed[row.ID] = line
		} else { // two lines with the same thicket_id: both unclear and new
			markUnclear(first) // listed once even if a third line shares the id
			markUnclear(line)
			rawl[first-1].matched = nil // the earlier claim is canceled too...
		}
	}

	// Pass 2: match the rest by title, and only to rows no id claimed (COL§7).
	// A claim on an already-claimed row makes only the title line unclear and
	// new; two title lines on one unclaimed row both become unclear and new.
	titleClaimed := map[uuid.UUID]int{} // row ID → line with the valid title claim
	for i := range rawl {
		e := &rawl[i]
		line := i + 1
		if e.matched != nil || unclear[line] { // already matched, or listed as a new row
			continue
		}
		if e.title == "" { // nothing to match on: a new row
			continue
		}
		switch rows := byTitle[strings.ToLower(e.title)]; len(rows) {
		case 0: // a title nothing has is simply a new row, not unclear
			continue
		case 1: // exactly one row has this title...
			row := rows[0]
			if _, taken := idClaimed[row.ID]; taken { // the row's valid claim is an id match: only this line is unclear and new
				markUnclear(line) // the id claim stays...
			} else if first, taken := titleClaimed[row.ID]; !taken { // this line claims the unclaimed row...
				e.matched = row
				titleClaimed[row.ID] = line
			} else { // two title lines on one row: both unclear and new...
				markUnclear(first)
				markUnclear(line)
				rawl[first-1].matched = nil // the earlier claim is canceled too...
			}
		default: // an ambiguous title: the line becomes a new row and is listed as unclear (COL§7)
			markUnclear(line)
		}
	}

	for line := range unclear { // each unclear line is listed once (COL§7)
		plan.Unclear = append(plan.Unclear, line)
	}
	slices.Sort(plan.Unclear)

	// Value pass: coerce every cell, count what blank cells would clear.
	for i := range rawl {
		e := &rawl[i]
		line := i + 1
		entry := planEntry{Line: line, Title: e.title, Matched: e.matched, Set: map[string]any{}}
		if len([]rune(entry.Title)) > 500 { // over the title limit (AGENTS §6)...
			entry.Title = string([]rune(entry.Title)[:500])                                                 // cut to 500 characters...
			entry.Invalid = append(entry.Invalid, InvalidCell{Line: line, Column: "Title", Value: e.title}) // and list the original value...
		}
		for colIndex, col := range cols {
			if col.IsTitle || col.IsThicketID || (col.Prop == nil && col.NewProp == nil) {
				continue // ignored columns carry no values. (COL§7)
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

			// Unchanged values stay untouched: a cell that renders like the matched
			// row's stored value goes into neither Set nor Unset (COL§7), so one-item
			// lists, [], "" and line endings round-trip byte-equal. \r\n normalizes
			// to \n on both sides before the comparison. Only applies when the line
			// actually updates that row; a created copy carries its values.
			if updateMatching && e.matched != nil {
				stored, has := e.matched.Properties[key]
				if has && normalizeLineEndings(cell) == normalizeLineEndings(csvValue(stored)) {
					continue
				}
			}

			value, ok := coerceCell(typ, cell)
			switch {
			case cell == "":
				// A blank cell unsets a value the row has (COL§7); missing
				// columns never touch anything. Only updates can unset; a copy
				// starts empty regardless of blanks in the file.
				if updateMatching && e.matched != nil && hasStoredValue(e.matched, key) {
					entry.Unset = append(entry.Unset, key)
					plan.Cleared++
				}
			case !ok:
				// Does not fit its type: stored as text and reported (COL§7).
				entry.Set[key] = cell
				entry.Invalid = append(entry.Invalid, InvalidCell{Line: line, Column: header, Value: cell})
			default:
				entry.Set[key] = value // kept in the row, even when parts are not options...
				if isOptionType(typ) { // in an optioned column, parts that cannot be options...
					for _, part := range valueStrings(value) { // are kept as text and listed invalid (COL§7)...
						if !canBeOption(key, part) { // over 100 chars / with a comma / bad tag name...
							entry.Invalid = append(entry.Invalid, InvalidCell{Line: line, Column: header, Value: part})
						}
					}
				}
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

// normalizeLineEndings turns \r\n into \n so cells and stored values compare
// equal regardless of which ending the file or value carries (COL§7).
func normalizeLineEndings(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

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
		props := map[string]any{}
		if len(row.Properties) > 0 {
			if err := json.Unmarshal(row.Properties, &props); err != nil {
				return Schema{}, nil, fmt.Errorf("parse properties: %w", err)
			}
		}
		existing = append(existing, ExistingRow{
			ID:         pgutil.FromUUID(row.ID),
			Title:      row.Title,
			Properties: props,
		})
	}
	return schema, existing, nil
}

// --- the import endpoint and job ---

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
func (s *Service) ImportHandler(ctx context.Context, q *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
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
	// One transaction for the whole import: the schema update, every
	// create and update with its revision either commit together or roll back;
	// the staged file is kept for a retry on any failure.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin import: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // canceled by the commit below...
	tq := db.New(tx)

	userRow, err := tq.GetUserByID(ctx, pgutil.UUID(userID)) // the user may have been deleted since enqueue...
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) { // a deleted user refuses the import and its file ...
			s.removeStagedFile(p.File)
			return nil, fmt.Errorf("get user: %w", err)
		}
		return nil, fmt.Errorf("get user: %w", err) // a transient error keeps the file for retry...
	}
	if userRow.DisabledAt.Valid { // disabled users are refused like in A/auth (api.md §1.5)...
		s.removeStagedFile(p.File)
		return nil, errors.New("import refused: the user is disabled")
	}
	actor := auth.User{ID: userID, Role: userRow.RoleKey}

	coll, err := s.loadWritable(ctx, tq, actor, collectionID) // membership may have been revoked since enqueue ...
	if err != nil {                                           // fail before writing anything...
		refused := errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) // not found or forbidden is permanent...
		if refused {
			s.removeStagedFile(p.File)
		} // ... so its file is removed... (COL§7).
		return nil, fmt.Errorf("check collection access: %w", err) // transient errors keep the file for retry. (COL§7)
	}

	doc, err := os.ReadFile(filepath.Join(s.importsDir(), p.File))
	if err != nil {
		return nil, fmt.Errorf("read staged file: %w", err)
	}

	schemaRow, err := tq.GetLiveCollectionSchemaByPage(ctx, pgutil.UUID(collectionID))
	if err != nil {
		return nil, fmt.Errorf("get schema: %w", err)
	}
	schema, err := ParseSchema(schemaRow.Schema)
	if err != nil {
		return nil, fmt.Errorf("stored schema is invalid: %w", err)
	}
	rows, err := tq.ListCollectionRows(ctx, pgutil.UUID(collectionID)) // read inside the transaction...
	if err != nil {
		return nil, fmt.Errorf("list rows: %w", err)
	}
	byID := map[uuid.UUID]db.Page{}
	existing := make([]ExistingRow, 0, len(rows))
	for _, row := range rows {
		props := map[string]any{}
		if len(row.Properties) > 0 {
			if err := json.Unmarshal(row.Properties, &props); err != nil {
				return nil, fmt.Errorf("parse properties of %s: %w", pgutil.FromUUID(row.ID), err)
			}
		}
		byID[pgutil.FromUUID(row.ID)] = row
		existing = append(existing, ExistingRow{
			ID:         pgutil.FromUUID(row.ID),
			Title:      row.Title,
			Properties: props,
		})
	}

	f, err := parseCSVFile(doc)
	if err != nil {
		return nil, fmt.Errorf("parse csv: %w", err)
	}
	plan, err := buildImportPlan(f, schema, existing, p.UpdateMatching) // copies keep equal values
	if err != nil {
		return nil, fmt.Errorf("plan import: %w", err)
	}

	if err := s.applyImportSchema(ctx, tq, collectionID, userID, schemaRow.Version, &schema, &plan); err != nil { // schema updates in the transaction...
		return nil, err
	}

	unclear := plan.Unclear // lists in the report are [], never null (COL§7)
	if unclear == nil {
		unclear = []int{}
	}
	report := importReport{Unclear: unclear, Invalid: []InvalidCell{}}
	for _, entry := range plan.Entries { // every row writes on the same transaction...
		report.Invalid = append(report.Invalid, entry.Invalid...)
		if entry.Matched == nil || !p.UpdateMatching { // creates go through the page save path...
			if err := s.createImportRow(ctx, tx, actor, coll, entry); err != nil {
				return nil, err
			}
			report.Created++ // ... and updates through it too...
			continue
		}
		updated, err := s.applyImportUpdate(ctx, tx, byID[entry.Matched.ID], entry, actor)
		if err != nil {
			return nil, err
		}
		if updated {
			report.Updated++
		}
	}

	if err := tx.Commit(ctx); err != nil { // all or nothing: one commit for the whole import...
		return nil, fmt.Errorf("commit import: %w", err)
	}
	s.removeStagedFile(p.File)  // the file is removed only after that commit...
	return json.Marshal(report) // a rolled-back run keeps its file for the retry ...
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
// concurrent edit still fails the write .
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
			if col.Prop == nil {
				continue
			}
			switch col.Prop.Type {
			case ref.PropertyTypeSelect, ref.PropertyTypeStatus, ref.PropertyTypeMultiSelect:
			default:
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
			for _, value := range valueStrings(v) { // unknown values join the options...
				if !hasOption(*target, value) && canBeOption(col.Prop.Key, value) { // unless they cannot be one (COL§2)...
					target.Options = append(target.Options, Option{Value: value, Color: ref.OptionColorGray})
					optionsChanged = true // then the schema grows...
				}
			}
		}
	}

	// The unknown columns become new properties.
	added := 0
	for i, key := range plan.NewPropertyKeys {
		if _, exists := byKey[key]; exists {
			continue
		}
		inferred := plan.NewProperties[i]
		schema.Properties = append(schema.Properties, Property{
			Key: key, Name: inferred.Name, Type: inferred.Type,
			Options: inferred.Options, Format: inferred.Format,
		})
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
	n, err := q.UpdateCollectionSchema(ctx, db.UpdateCollectionSchemaParams{ // the version read when...
		PageID:    pgutil.UUID(collectionID), // ...the job loaded the schema ...
		Schema:    stored,
		UpdatedBy: pgutil.UUID(userID), // ... so a concurrent edit still fails the write.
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

// valueStrings lists the strings a stored value carries: a bare string, or
// the string entries of a list.
func valueStrings(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		out := []string{}
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// createImportRow inserts one new row: a child page of the collection whose
// front-matter carries the plan's values (COL§7).
func (s *Service) createImportRow(ctx context.Context, exec db.DBTX, actor auth.User, coll db.Page, entry planEntry) error {
	fm := "" // the row's front matter is built from its cells...
	if len(entry.Set) > 0 {
		built, err := frontmatter.Patch("", entry.Set, nil)
		if err != nil {
			return fmt.Errorf("front-matter for line %d: %w", entry.Line, err) // the title stays out of logs.
		}
		fm = built
	}
	parentID := pgutil.FromUUID(coll.ID)                             // a child of the collection...
	_, err := s.pages.CreateInTx(ctx, exec, actor, page.CreateInput{ // created inside the import's transaction ...
		SpaceID:        pgutil.FromUUID(coll.SpaceID),
		ParentID:       &parentID,
		Title:          entry.Title,
		FrontmatterRaw: fm,
	})
	if err != nil {
		return fmt.Errorf("create imported row at line %d: %w", entry.Line, err) // the title stays out of logs; the handler rolls back...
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

	title := row.Title // the write lands on exec; the import handler commits ...
	if titleChanged {
		title = entry.Title
	}
	if err := s.pages.WriteRow(ctx, exec, row, title, entry.Set, entry.Unset, actor, true); err != nil { // one revision per updated row...
		return false, fmt.Errorf("update imported row %s: %w", pgutil.FromUUID(row.ID), err) // ... inside the same transaction...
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
