package collection

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// ExistingRow is a live row of the collection, for import matching (COL§7).
type ExistingRow struct {
	ID         uuid.UUID
	Title      string
	Properties map[string]any
}

// columnRole is what one CSV column is for.
type columnRole int

const (
	columnIgnored  columnRole = iota // neither a header nor a value (COL§7)
	columnID                         // thicket_id: matches rows, never a property
	columnTitle                      // the row's title
	columnExisting                   // a property of the schema
	columnNew                        // an unknown column: a new property
)

// planColumn is one CSV column's role in the import. Prop is set for the two
// property roles.
type planColumn struct {
	Header string
	Role   columnRole
	Prop   Property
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
	Columns       []planColumn
	Entries       []planEntry
	NewProperties []Property
	Unclear       []int // line numbers whose match was unclear
	Cleared       int   // values blank cells would clear
}

// columnIndex returns the index of the one column with a role, or -1. It is for
// columnID and columnTitle, which a file has at most once.
func columnIndex(cols []planColumn, role columnRole) int {
	return slices.IndexFunc(cols, func(c planColumn) bool { return c.Role == role })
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
	plan := ImportPlan{Columns: planColumns(f, schema)}
	for _, col := range plan.Columns {
		if col.Role == columnNew {
			plan.NewProperties = append(plan.NewProperties, col.Prop)
		}
	}
	matches, unclear := matchLines(f, plan.Columns, existing)
	plan.Unclear = unclear
	plan.Entries, plan.Cleared = planValues(f, plan.Columns, matches, updateMatching)
	return plan, nil
}

// planColumns gives every column its role and infers the new properties.
func planColumns(f csvFile, schema Schema) []planColumn {
	byName := map[string]Property{}
	for _, p := range schema.Properties {
		byName[strings.ToLower(p.Name)] = p
	}

	// The roles a header decides. A column no header places is new, unless it is
	// empty or becomes the title below.
	cols := make([]planColumn, len(f.headers))
	for i, header := range f.headers {
		lower := strings.ToLower(strings.TrimSpace(header))
		p, known := byName[lower]
		col := planColumn{Header: header}
		switch {
		case lower == "thicket_id":
			col.Role = columnID
		case lower == "title":
			col.Role = columnTitle
		case known:
			col.Role, col.Prop = columnExisting, p
		case lower != "" || f.columnHasValue(i):
			col.Role = columnNew
		}
		cols[i] = col
	}

	// Without a Title header, the first column that matches no property feeds the
	// title (COL§7).
	if columnIndex(cols, columnTitle) == -1 {
		if i := columnIndex(cols, columnNew); i >= 0 {
			cols[i].Role = columnTitle
		}
	}

	// Derive the new columns' keys in file order so two cannot clash, then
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
	for i := range cols {
		if cols[i].Role != columnNew {
			continue
		}
		values := []string{}
		for _, rec := range f.records {
			if cell := f.cell(rec, i); cell != "" {
				values = append(values, cell)
			}
		}
		header := cols[i].Header
		key := deriveImportKey(header, taken)
		taken[key] = true
		cols[i].Prop = inferColumn(key, header, values)
		cols[i].Prop.Name = deriveImportName(header, takenNames)
	}
	return cols
}

// matchLines finds the existing row of every line, nil for a new one:
// thicket_id first, then a unique title. A row two lines claim makes both lines
// unclear, and an unclear line becomes a new row (COL§7). unclear is sorted.
func matchLines(f csvFile, cols []planColumn, existing []ExistingRow) (matches []*ExistingRow, unclear []int) {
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

	matches = make([]*ExistingRow, len(f.records))
	// Each unclear line is listed once, in file order (COL§7).
	isUnclear := map[int]bool{} // line number → already listed as unclear
	markUnclear := func(line int) { isUnclear[line] = true }

	// Pass 1: resolve all thicket_id matches; they win over titles (COL§7).
	// Two lines with the same id both become unclear and new.
	idClaimed := map[uuid.UUID]int{} // row ID → line with the valid id claim
	idColumn := columnIndex(cols, columnID)
	for i, rec := range f.records {
		line := i + 1
		id, err := uuid.Parse(strings.TrimSpace(f.cell(rec, idColumn)))
		if err != nil { // no id on this line: title matching in pass 2
			continue
		}
		row, ok := byID[id]
		if !ok { // an unknown id falls back to title matching in pass 2
			continue
		}
		if first, taken := idClaimed[row.ID]; !taken { // this line claims the row
			matches[i] = row
			idClaimed[row.ID] = line
		} else { // two lines with the same thicket_id: both unclear and new
			markUnclear(first) // listed once even if a third line shares the id
			markUnclear(line)
			matches[first-1] = nil
		}
	}

	// Pass 2: match the rest by title, and only to rows no id claimed (COL§7).
	// A claim on an already-claimed row makes only the title line unclear and
	// new; two title lines on one unclaimed row both become unclear and new.
	titleClaimed := map[uuid.UUID]int{} // row ID → line with the valid title claim
	titleColumn := columnIndex(cols, columnTitle)
	for i, rec := range f.records {
		line := i + 1
		if matches[i] != nil || isUnclear[line] { // already matched, or listed as a new row
			continue
		}
		title := f.cell(rec, titleColumn)
		if title == "" { // nothing to match on: a new row
			continue
		}
		switch rows := byTitle[strings.ToLower(title)]; len(rows) {
		case 0: // a title nothing has is simply a new row, not unclear
			continue
		case 1:
			row := rows[0]
			if _, taken := idClaimed[row.ID]; taken { // the row's valid claim is an id match: only this line is unclear and new
				markUnclear(line)
			} else if first, taken := titleClaimed[row.ID]; !taken {
				matches[i] = row
				titleClaimed[row.ID] = line
			} else {
				markUnclear(first)
				markUnclear(line)
				matches[first-1] = nil
			}
		default: // an ambiguous title: the line becomes a new row and is listed as unclear (COL§7)
			markUnclear(line)
		}
	}

	for line := range isUnclear {
		unclear = append(unclear, line)
	}
	slices.Sort(unclear)
	return matches, unclear
}

// planValues coerces every cell into its line's changes, and counts the values
// blank cells would clear.
func planValues(f csvFile, cols []planColumn, matches []*ExistingRow, updateMatching bool) (entries []planEntry, cleared int) {
	titleColumn := columnIndex(cols, columnTitle)
	for i, rec := range f.records {
		line, matched, title := i+1, matches[i], f.cell(rec, titleColumn)
		entry := planEntry{Line: line, Title: title, Matched: matched, Set: map[string]any{}}
		// A title over the limit is cut, and the original listed.
		if len([]rune(entry.Title)) > 500 {
			entry.Title = string([]rune(entry.Title)[:500])
			entry.Invalid = append(entry.Invalid, InvalidCell{Line: line, Column: "Title", Value: title})
		}
		for colIndex, col := range cols {
			if col.Role != columnExisting && col.Role != columnNew {
				continue
			}
			cell := f.cell(rec, colIndex)
			key, typ, header := col.Prop.Key, col.Prop.Type, col.Header
			if col.Role == columnExisting {
				header = col.Prop.Name
			}

			// Unchanged values stay untouched: a cell that renders like the matched
			// row's stored value goes into neither Set nor Unset (COL§7), so one-item
			// lists, [], "" and line endings round-trip byte-equal. \r\n normalizes
			// to \n on both sides before the comparison. Only applies when the line
			// actually updates that row; a created copy carries its values.
			if updateMatching && matched != nil {
				stored, has := matched.Properties[key]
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
				if updateMatching && matched != nil && hasStoredValue(matched, key) {
					entry.Unset = append(entry.Unset, key)
					cleared++
				}
			case !ok:
				// Does not fit its type: stored as text and reported (COL§7).
				entry.Set[key] = cell
				entry.Invalid = append(entry.Invalid, InvalidCell{Line: line, Column: header, Value: cell})
			default:
				entry.Set[key] = value
				// Parts that cannot be options stay in the cell and are listed (COL§7).
				if isOptionType(typ) {
					for _, part := range valueStrings(value) {
						if !canBeOption(key, part) {
							entry.Invalid = append(entry.Invalid, InvalidCell{Line: line, Column: header, Value: part})
						}
					}
				}
			}
		}
		entries = append(entries, entry)
	}
	return entries, cleared
}

// hasStoredValue reports whether a row stores a non-nil value for key.
func hasStoredValue(row *ExistingRow, key string) bool {
	v, ok := row.Properties[key]
	return ok && v != nil
}

// normalizeLineEndings turns \r\n into \n so cells and stored values compare
// equal regardless of which ending the file or value carries (COL§7).
func normalizeLineEndings(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
