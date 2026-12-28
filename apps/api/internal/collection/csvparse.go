package collection

import (
	"encoding/csv"
	"fmt"
	"strings"

	"github.com/flungster/thicket/apps/api/internal/ref"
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
		if lower == "" {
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
	for _, rec := range f.records {
		if f.cell(rec, i) != "" {
			return true
		}
	}
	return false
}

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
