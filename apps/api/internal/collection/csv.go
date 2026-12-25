// csv.go — the view CSV export (specs/collections.md §7, specs/api.md §2.9):
// all rows matching the view's filter, in its order, as `thicket_id`,
// `Title`, then the visible columns in view order headed by property name.
// Multi-values are joined with ", "; other values are written as stored —
// including ones a spreadsheet would read as a formula.

package collection

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
)

// ExportView renders one saved view's rows as a CSV document (COL§7). The
// view must name a live view of a collection the caller may read.
func (s *Service) ExportView(ctx context.Context, actor auth.User, viewID uuid.UUID) ([]byte, error) {
	q := db.New(s.pool)
	viewRow, err := q.GetLiveCollectionView(ctx, pgutil.UUID(viewID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get view: %w", err)
	}
	pageID := pgutil.FromUUID(viewRow.CollectionPageID)
	schemaRow, err := s.loadSchema(ctx, q, actor, pageID)
	if err != nil {
		return nil, err
	}
	schema, def, err := s.resolveDefinition(ctx, q, actor, pageID, schemaRow, viewID, nil)
	if err != nil {
		return nil, err
	}

	opts := QueryOpts{ParentID: pgutil.UUID(pageID)}
	query, err := BuildExportQuery(def, schema, opts)
	if err != nil {
		return nil, compileError(err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setQueryTimeout(ctx, tx); err != nil {
		return nil, err
	}
	rows, err := runPageQuery(ctx, tx, query)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}

	return renderCSV(schema, def, rows), nil
}

// exportColumn is one CSV column after the fixed thicket_id and Title:
// Key is the property key, empty for the title column.
type exportColumn struct {
	Header string
	Key    string
}

// renderCSV writes the document: the header row, then every row in the
// query's order with its stored values.
func renderCSV(schema Schema, def ViewDefinition, rows []pageRow) []byte {
	columns := exportColumns(schema, def)
	buf := bytes.Buffer{}
	w := csv.NewWriter(&buf)

	header := append([]string{"thicket_id", "Title"}, columnHeaders(columns)...)
	if err := w.Write(header); err != nil {
		return nil // headers never fail: strings only
	}
	for _, row := range rows {
		record := make([]string, 0, len(header))
		record = append(record, pgutil.FromUUID(row.id).String(), row.title)
		for _, col := range columns {
			record = append(record, csvValue(row.properties[col.Key]))
		}
		if err := w.Write(record); err != nil {
			return nil
		}
	}
	w.Flush()
	return buf.Bytes()
}

func columnHeaders(columns []exportColumn) []string {
	out := make([]string, 0, len(columns))
	for _, col := range columns {
		out = append(out, col.Header)
	}
	return out
}

// exportColumns lays out the CSV columns (COL§7): the visible columns in
// view order, headed by property name. The reserved `title` key is skipped —
// Title is already a column — and so is a column whose property left the
// schema. A view with no columns exports every property in schema order.
func exportColumns(schema Schema, def ViewDefinition) []exportColumn {
	byKey := indexProps(schema)
	collect := func(key string) []exportColumn {
		if key == "title" {
			return nil
		}
		p, ok := byKey[key]
		if !ok {
			return nil
		}
		return []exportColumn{{Header: p.Name, Key: p.Key}}
	}
	if len(def.Columns) == 0 {
		out := []exportColumn{}
		for _, p := range schema.Properties {
			out = append(out, collect(p.Key)...)
		}
		return out
	}
	out := []exportColumn{}
	seen := map[string]bool{}
	for _, col := range def.Columns {
		if seen[col.Key] {
			continue
		}
		seen[col.Key] = true
		out = append(out, collect(col.Key)...)
	}
	return out
}

// csvValue renders one stored property value for the CSV: nil is empty,
// strings and stored scalars stay as they are, lists are joined with ", "
// and anything else falls back to its JSON form.
func csvValue(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case []any:
		parts := make([]string, 0, len(v))
		for _, entry := range v {
			parts = append(parts, csvValue(entry))
		}
		return strings.Join(parts, ", ")
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}
