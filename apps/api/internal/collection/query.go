// The view query compiler (specs/collections.md §3–§4). This file is the
// one place in the codebase where SQL is built dynamically; engineering
// standards §3.2 allows exactly this exception for the Collections view
// compiler. The rules are COL§4:
//
//   - every property key and every value is a bind parameter;
//   - the only identifiers interpolated are `title` → p.title and
//     `position` → p.position, from a fixed Go map;
//   - equality and MULTI_SELECT CONTAINS use jsonb containment (@>), whose
//     shape the jsonb_path_ops index supports;
//   - casts are guarded by CASE, never by AND, so a row holding a number
//     where a date belongs cannot fail the query;
//   - a filter compiles to a WHERE fragment; groups reuse the same compiler
//     with the group added as a condition.

package collection

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/ref"
)

// --- the view definition (COL§3) ---

// ViewDefinition is the decoded shape of collection_views.definition. Every
// field is optional; an empty definition shows all rows in the default order.
type ViewDefinition struct {
	Columns  []ViewColumn    `json:"columns"`
	Filter   any             `json:"filter"`
	Sort     []ViewSort      `json:"sort"`
	GroupBy  *string         `json:"groupBy"`
	Board    *BoardDef       `json:"board"`
	RowOrder json.RawMessage `json:"rowOrder"` // reserved (COL§3)
}

// ViewColumn is one visible property column (COL§3).
type ViewColumn struct {
	Key   string `json:"key"`
	Width *int   `json:"width"`
}

// ViewSort is one sort key (COL§3): at most three per view.
type ViewSort struct {
	Property  string            `json:"property"`
	Direction ref.SortDirection `json:"direction"`
}

// BoardDef is the board configuration of a BOARD view (COL§3).
type BoardDef struct {
	CardProperties  []string `json:"cardProperties"`
	ColumnOrder     []string `json:"columnOrder"`
	HideEmptyGroups *bool    `json:"hideEmptyGroups"`
}

const (
	maxFilterDepth    = 3
	maxFilterConds    = 20
	maxSortKeys       = 3
	minColumnWidth    = 60
	maxColumnWidth    = 800
	rowsQueryLimitCap = 200
)

// ParseViewDefinition decodes and validates a view definition for a view of
// the given type (COL§3): structure, the operator table, column widths and
// the sort count. Every failure is a validation failure (400).
func ParseViewDefinition(raw []byte, viewType ref.ViewType) (ViewDefinition, error) {
	var def ViewDefinition
	if len(raw) > 0 {
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&def); err != nil {
			return ViewDefinition{}, fmt.Errorf("view definition: %w", err)
		}
	}
	if err := def.Validate(viewType); err != nil {
		return ViewDefinition{}, err
	}
	return def, nil
}

// Validate checks the structural rules of COL§3. The schema is needed for
// the operator table, which is resolved at compile time; here only the
// shape is checked.
func (d ViewDefinition) Validate(viewType ref.ViewType) error {
	for i, c := range d.Columns {
		if c.Key == "" {
			return fmt.Errorf("columns[%d]: key is required", i)
		}
		if c.Width != nil && (*c.Width < minColumnWidth || *c.Width > maxColumnWidth) {
			return fmt.Errorf("columns[%d]: width must be between %d and %d", i, minColumnWidth, maxColumnWidth)
		}
	}
	if len(d.Sort) > maxSortKeys {
		return fmt.Errorf("sort takes at most %d keys", maxSortKeys)
	}
	for i, s := range d.Sort {
		if s.Property == "" {
			return fmt.Errorf("sort[%d]: property is required", i)
		}
		if !s.Direction.Valid() {
			return fmt.Errorf("sort[%d]: direction must be ASC or DESC", i)
		}
	}
	if d.Filter != nil {
		conds, depth, err := checkFilter(d.Filter, 1)
		if err != nil {
			return err
		}
		if conds > maxFilterConds {
			return fmt.Errorf("filter takes at most %d conditions", maxFilterConds)
		}
		if depth > maxFilterDepth {
			return fmt.Errorf("filter nests at most %d levels", maxFilterDepth)
		}
	}
	if d.Board != nil {
		if viewType != ref.ViewTypeBoard {
			return fmt.Errorf("board is only for board views")
		}
		if len(d.Board.ColumnOrder) == 0 {
			return fmt.Errorf("board needs a columnOrder")
		}
		if d.GroupBy == nil {
			return fmt.Errorf("board views group by a property")
		}
	}
	if viewType == ref.ViewTypeBoard && d.Board == nil {
		return fmt.Errorf("board views need a board configuration")
	}
	return nil
}

// checkFilter counts conditions and measures depth (a condition is depth 1,
// each and/or level adds one).
func checkFilter(node any, depth int) (conds, maxDepth int, err error) {
	n, ok := node.(map[string]any)
	if !ok {
		return 0, 0, fmt.Errorf("filter must be an object")
	}
	if children, isAnd := n["and"]; isAnd {
		list, ok := children.([]any)
		if !ok || len(list) == 0 {
			return 0, 0, fmt.Errorf("filter and must be a non-empty array")
		}
		for _, child := range list {
			c, m, err := checkFilter(child, depth+1)
			if err != nil {
				return 0, 0, err
			}
			conds += c
			if m > maxDepth {
				maxDepth = m
			}
		}
		return conds, maxDepth, nil
	}
	if children, isOr := n["or"]; isOr {
		list, ok := children.([]any)
		if !ok || len(list) == 0 {
			return 0, 0, fmt.Errorf("filter or must be a non-empty array")
		}
		for _, child := range list {
			c, m, err := checkFilter(child, depth+1)
			if err != nil {
				return 0, 0, err
			}
			conds += c
			if m > maxDepth {
				maxDepth = m
			}
		}
		return conds, maxDepth, nil
	}
	if _, hasProp := n["property"]; !hasProp {
		return 0, 0, fmt.Errorf("filter node is neither and, or nor a condition")
	}
	return 1, depth, nil
}

// --- the compiler (COL§4) ---

// allowedOps is the operator table of COL§3: which ref.FilterOperator keys
// each property type accepts. title behaves as TEXT.
var allowedOps = map[ref.PropertyType]map[ref.FilterOperator]bool{
	ref.PropertyTypeText: {
		ref.FilterOperatorEq: true, ref.FilterOperatorNeq: true,
		ref.FilterOperatorContains: true, ref.FilterOperatorNotContains: true,
		ref.FilterOperatorStartsWith: true,
		ref.FilterOperatorIsEmpty:    true, ref.FilterOperatorIsNotEmpty: true,
	},
	ref.PropertyTypeUrl: {
		ref.FilterOperatorEq: true, ref.FilterOperatorNeq: true,
		ref.FilterOperatorContains: true, ref.FilterOperatorNotContains: true,
		ref.FilterOperatorStartsWith: true,
		ref.FilterOperatorIsEmpty:    true, ref.FilterOperatorIsNotEmpty: true,
	},
	ref.PropertyTypeNumber: {
		ref.FilterOperatorEq: true, ref.FilterOperatorNeq: true,
		ref.FilterOperatorGt: true, ref.FilterOperatorGte: true,
		ref.FilterOperatorLt: true, ref.FilterOperatorLte: true,
		ref.FilterOperatorIsEmpty: true, ref.FilterOperatorIsNotEmpty: true,
	},
	ref.PropertyTypeDate: {
		ref.FilterOperatorEq: true,
		ref.FilterOperatorGt: true, ref.FilterOperatorGte: true,
		ref.FilterOperatorLt: true, ref.FilterOperatorLte: true,
		ref.FilterOperatorIsEmpty: true, ref.FilterOperatorIsNotEmpty: true,
	},
	ref.PropertyTypeSelect: {
		ref.FilterOperatorEq: true, ref.FilterOperatorNeq: true,
		ref.FilterOperatorIn: true, ref.FilterOperatorNotIn: true,
		ref.FilterOperatorIsEmpty: true, ref.FilterOperatorIsNotEmpty: true,
	},
	ref.PropertyTypeStatus: {
		ref.FilterOperatorEq: true, ref.FilterOperatorNeq: true,
		ref.FilterOperatorIn: true, ref.FilterOperatorNotIn: true,
		ref.FilterOperatorIsEmpty: true, ref.FilterOperatorIsNotEmpty: true,
	},
	ref.PropertyTypePerson: {
		ref.FilterOperatorEq: true, ref.FilterOperatorNeq: true,
		ref.FilterOperatorIn: true, ref.FilterOperatorNotIn: true,
		ref.FilterOperatorIsEmpty: true, ref.FilterOperatorIsNotEmpty: true,
	},
	ref.PropertyTypeMultiSelect: {
		ref.FilterOperatorContains: true, ref.FilterOperatorNotContains: true,
		ref.FilterOperatorIn:      true,
		ref.FilterOperatorIsEmpty: true, ref.FilterOperatorIsNotEmpty: true,
	},
	ref.PropertyTypeCheckbox: {
		ref.FilterOperatorEq: true,
	},
	ref.PropertyTypePageLink: {
		ref.FilterOperatorContains: true,
		ref.FilterOperatorIsEmpty:  true, ref.FilterOperatorIsNotEmpty: true,
	},
}

// CompileError marks the problems the endpoint reports as 400
// VALIDATION_FAILED (COL§4 rule 1).
type CompileError struct{ Msg string }

func (e *CompileError) Error() string { return e.Msg }

func compileErrf(format string, args ...any) error {
	return &CompileError{Msg: fmt.Sprintf(format, args...)}
}

// QueryOpts carries what a compiled query needs beyond the definition: the
// collection, the page limit, the viewer's time zone (for TODAY tokens) and
// an optional keyset cursor.
type QueryOpts struct {
	ParentID pgtype.UUID
	Limit    int
	TZ       *time.Location
	Cursor   []byte // base64url keyset cursor, may be nil
	// Group adds one group as a condition, so the rows of a group use the
	// same compiler (COL§4 rule 9). Value nil means the "No value" group.
	Group *GroupCond
	// RowIDs limits the result to those row ids (the query's rowIds, max
	// 200). Empty means no limit.
	RowIDs []pgtype.UUID
}

// GroupCond is one group of a grouped view (COL§3.1).
type GroupCond struct {
	Key   string
	Value any // string, float64 or bool; nil is "No value"
}

// BuiltQuery is a compiled SELECT, ready to run: SQL plus bind args. The
// caller runs it inside a transaction with SET LOCAL statement_timeout =
// '5s' (COL§4 rule 7).
type BuiltQuery struct {
	SQL  string
	Args []any
}

// builder accumulates bind args and hands out placeholder numbers.
type builder struct {
	args   []any
	schema map[string]Property
	tz     *time.Location
}

func newBuilder(schema Schema, tz *time.Location) *builder {
	return &builder{schema: indexProps(schema), tz: tz}
}

func (b *builder) bind(v any) string {
	b.args = append(b.args, v)
	return "$" + strconv.Itoa(len(b.args))
}

// key binds a property key: always a parameter, never an identifier
// (COL§4 rule 3). The cast resolves the operator overloads: -> and ? accept
// text and more, and an untyped parameter is ambiguous.
func (b *builder) key(k string) string { return "(" + b.bind(k) + "::text)" }

// prop resolves a filter/sort property: a schema key or the reserved
// `title` (COL§2/§4 rule 1).
func (b *builder) prop(name string) (Property, bool) {
	if name == "title" {
		return Property{Key: "title", Name: "Title", Type: ref.PropertyTypeText}, true
	}
	p, ok := b.schema[name]
	return p, ok
}

// BuildRowsQuery compiles the view's rows query (COL§4): base, filter,
// sort, keyset pagination and limit. Sort keys with no key set follow the
// built-in order; group conditions are appended after the filter.
func BuildRowsQuery(def ViewDefinition, schema Schema, opts QueryOpts) (BuiltQuery, error) {
	// The query service asks for limit+1 to detect a further page; the cap is
	// 200, so allow one more for that over-fetch. Anything higher falls back
	// to the cap itself.
	if opts.Limit <= 0 || opts.Limit > rowsQueryLimitCap+1 {
		opts.Limit = rowsQueryLimitCap
	}
	return buildSelectQuery(def, schema, opts, opts.Limit)
}

// BuildExportQuery compiles the same rows query for a CSV export (COL§7):
// the filter and the order, no LIMIT — the export takes every matching row
// in the view's order.
func BuildExportQuery(def ViewDefinition, schema Schema, opts QueryOpts) (BuiltQuery, error) {
	return buildSelectQuery(def, schema, opts, 0)
}

// buildSelectQuery writes the SELECT shared by the rows query and the export:
// limit <= 0 means no LIMIT clause.
func buildSelectQuery(def ViewDefinition, schema Schema, opts QueryOpts, limit int) (BuiltQuery, error) {
	b := newBuilder(schema, opts.TZ)

	where, err := b.whereClause(def, opts)
	if err != nil {
		return BuiltQuery{}, err
	}
	sb := strings.Builder{}
	// Named columns only: runPageQuery scans them positionally, and a new
	// pages column must not shift the result set (COL§5).
	sb.WriteString("SELECT p.id, p.created_at, p.updated_at, p.deleted_at, p.space_id, " +
		"p.parent_id, p.position, p.title, p.icon, p.frontmatter_raw, p.properties, " +
		"p.content_md, p.version, p.search, p.created_by, p.updated_by, p.is_collection " +
		"FROM pages p WHERE ")
	sb.WriteString(where)

	keyset, err := b.keysetPredicate(def.Sort, opts.Cursor)
	if err != nil {
		return BuiltQuery{}, err
	}
	if keyset != "" {
		sb.WriteString(" AND ")
		sb.WriteString(keyset)
	}

	orderBy, err := b.orderBy(def.Sort)
	if err != nil {
		return BuiltQuery{}, err
	}
	sb.WriteString(" ORDER BY ")
	if orderBy != "" {
		sb.WriteString(orderBy)
		sb.WriteString(", ")
	}
	sb.WriteString("p.position, p.id")

	if limit > 0 {
		sb.WriteString(" LIMIT ")
		sb.WriteString(b.bind(limit))
	}

	return BuiltQuery{SQL: sb.String(), Args: b.args}, nil
}

// BuildCountQuery compiles the view's total row count: the same filter,
// group and row-id conditions as the rows query, without sort, cursor or
// limit. It backs the query response's `total`.
func BuildCountQuery(def ViewDefinition, schema Schema, opts QueryOpts) (BuiltQuery, error) {
	b := newBuilder(schema, opts.TZ)
	where, err := b.whereClause(def, opts)
	if err != nil {
		return BuiltQuery{}, err
	}
	sb := strings.Builder{}
	sb.WriteString("SELECT count(*) FROM pages p WHERE ")
	sb.WriteString(where)
	return BuiltQuery{SQL: sb.String(), Args: b.args}, nil
}

// whereClause renders the fixed base plus filter, group and row-id
// conditions shared by the rows and count queries (COL§4 rules 2–3, 9).
func (b *builder) whereClause(def ViewDefinition, opts QueryOpts) (string, error) {
	sb := strings.Builder{}
	sb.WriteString("p.parent_id = ")
	sb.WriteString(b.bind(opts.ParentID))
	sb.WriteString(" AND p.deleted_at IS NULL")

	if def.Filter != nil {
		where, err := b.node(def.Filter)
		if err != nil {
			return "", err
		}
		sb.WriteString(" AND ")
		sb.WriteString(where)
	}
	if opts.Group != nil {
		where, err := b.groupCondition(*opts.Group)
		if err != nil {
			return "", err
		}
		sb.WriteString(" AND ")
		sb.WriteString(where)
	}
	if len(opts.RowIDs) > 0 {
		sb.WriteString(" AND p.id = ANY(")
		sb.WriteString(b.bind(opts.RowIDs))
		sb.WriteString("::uuid[])")
	}
	return sb.String(), nil
}

// BuildGroupTotalsQuery compiles the per-group row counts of a grouped view
// (COL§3.1): the same filter, grouped by the group expression.
func BuildGroupTotalsQuery(def ViewDefinition, schema Schema, opts QueryOpts) (BuiltQuery, error) {
	if def.GroupBy == nil {
		return BuiltQuery{}, compileErrf("the view does not group")
	}
	prop, ok := indexProps(schema)[*def.GroupBy]
	if !ok {
		return BuiltQuery{}, compileErrf("group: unknown property %q", *def.GroupBy)
	}
	switch prop.Type {
	case ref.PropertyTypeSelect, ref.PropertyTypeStatus, ref.PropertyTypePerson, ref.PropertyTypeCheckbox:
	default:
		return BuiltQuery{}, compileErrf("group: %s cannot group", prop.Type)
	}
	b := newBuilder(schema, opts.TZ)
	sb := strings.Builder{}
	sb.WriteString("SELECT ")
	sb.WriteString(b.groupExpr(*def.GroupBy))
	sb.WriteString(" AS value, count(*) AS total FROM pages p WHERE p.parent_id = ")
	sb.WriteString(b.bind(opts.ParentID))
	sb.WriteString(" AND p.deleted_at IS NULL")
	if def.Filter != nil {
		where, err := b.node(def.Filter)
		if err != nil {
			return BuiltQuery{}, err
		}
		sb.WriteString(" AND ")
		sb.WriteString(where)
	}
	sb.WriteString(" GROUP BY 1")
	return BuiltQuery{SQL: sb.String(), Args: b.args}, nil
}

// groupExpr renders one row's group value (COL§3.1, R6-F29). The same
// expression feeds the totals query and each group's row condition, so a
// group's total always equals its rows:
//   - CHECKBOX splits into 'true'/'false'; missing counts as unchecked.
//   - SELECT and STATUS take the stored value only when it is a non-empty string.
//   - PERSON takes a list's first entry; anything else that is not a non-empty string gives NULL.
//   - NULL groups the "No value" rows (missing, invalid and empty values).
func (b *builder) groupExpr(key string) string {
	p, _ := b.prop(key)
	k := "(" + b.bind(key) + "::text)" // bind once; the CASE reuses the same parameter.
	switch p.Type {
	case ref.PropertyTypeCheckbox:
		return fmt.Sprintf("CASE WHEN p.properties -> %s = 'true'::jsonb THEN 'true' ELSE 'false' END", k)
	case ref.PropertyTypeSelect, ref.PropertyTypeStatus:
		return fmt.Sprintf(
			"CASE WHEN jsonb_typeof(p.properties -> %s) = 'string' AND p.properties ->> %s <> '' THEN p.properties ->> %s END",
			k, k, k)
	case ref.PropertyTypePerson: // lists group under their first entry.
		return fmt.Sprintf(
			"CASE WHEN jsonb_typeof(p.properties -> %s) = 'array' THEN "+
				"CASE WHEN jsonb_typeof((p.properties -> %s) -> 0) = 'string' AND (p.properties -> %s) ->> 0 <> '' THEN (p.properties -> %s) ->> 0 END "+
				"WHEN jsonb_typeof(p.properties -> %s) = 'string' AND p.properties ->> %s <> '' THEN p.properties ->> %s END",
			k, k, k, k, k, k, k)
	default: // should not happen: BuildGroupTotalsQuery and groupCondition gate the type.
		return fmt.Sprintf("p.properties ->> %s", k)
	}
}

// groupCondition compiles one group as a filter condition (COL§4 rule 9). It
// applies the same expression the totals query uses, so a group's rows always
// match its total (R6-F29): `expr = $v` for a named group, `expr IS NULL`
// for "No value".
func (b *builder) groupCondition(g GroupCond) (string, error) {
	p, ok := b.prop(g.Key)
	if !ok {
		return "", compileErrf("group: unknown property %q", g.Key)
	}
	expr := b.groupExpr(g.Key) // binds the key parameter first...
	if g.Value == nil {
		return fmt.Sprintf("(%s) IS NULL", expr), nil // ... missing, invalid and empty values.
	}
	if p.Type == ref.PropertyTypeCheckbox { // true or false; missing counts as unchecked.
		truthy, ok := g.Value.(bool)
		if !ok {
			return "", compileErrf("CHECKBOX groups by true or false")
		}
		v := "false" // the expression renders unchecked and missing as 'false'.
		if truthy {
			v = "true"
		}
		return fmt.Sprintf("(%s) = %s", expr, b.bind(v)), nil
	}
	s, ok := g.Value.(string) // groupValue guarantees a string for every other type.
	if !ok {
		return "", compileErrf("group value must be a string")
	}
	return fmt.Sprintf("(%s) = %s", expr, b.bind(s)), nil
}

// --- filter compilation ---

var dateTokenPattern = regexp.MustCompile(`^TODAY([+-]\d{1,3})?$`)

func (b *builder) node(raw any) (string, error) {
	n, ok := raw.(map[string]any)
	if !ok {
		return "", compileErrf("filter must be an object")
	}
	if children, isAnd := n["and"]; isAnd {
		return b.groupNode("and", children)
	}
	if children, isOr := n["or"]; isOr {
		return b.groupNode("or", children)
	}
	return b.condition(n)
}

func (b *builder) groupNode(kind string, children any) (string, error) {
	list, ok := children.([]any)
	if !ok || len(list) == 0 {
		return "", compileErrf("filter %s must be a non-empty array", kind)
	}
	parts := make([]string, 0, len(list))
	for _, child := range list {
		sql, err := b.node(child)
		if err != nil {
			return "", err
		}
		parts = append(parts, sql)
	}
	joiner := " AND "
	if kind == "or" {
		joiner = " OR "
	}
	return "(" + strings.Join(parts, joiner) + ")", nil
}

func (b *builder) condition(n map[string]any) (string, error) {
	key, _ := n["property"].(string)
	op := ref.FilterOperator("")
	if s, _ := n["op"].(string); s != "" {
		op = ref.FilterOperator(s)
	}
	if key == "" {
		return "", compileErrf("filter condition needs a property")
	}
	if !op.Valid() {
		return "", compileErrf("filter condition has unknown op %q", n["op"])
	}
	p, ok := b.prop(key)
	if !ok {
		return "", compileErrf("filter: unknown property %q", key)
	}
	ops, typeOK := allowedOps[p.Type]
	if !typeOK || !ops[op] {
		return "", compileErrf("op %s does not apply to %s", op, p.Type)
	}
	value, hasValue := n["value"]
	switch op {
	case ref.FilterOperatorIsEmpty, ref.FilterOperatorIsNotEmpty:
		if hasValue {
			return "", compileErrf("%s takes no value", op)
		}
	default:
		if !hasValue {
			return "", compileErrf("%s needs a value", op)
		}
	}

	// Property access: the key is a bind parameter (COL§4 rule 3).
	if key == "title" {
		switch op {
		case ref.FilterOperatorIsEmpty:
			return "p.title = ''", nil
		case ref.FilterOperatorIsNotEmpty:
			return "p.title <> ''", nil
		case ref.FilterOperatorEq:
			return "p.title = " + b.bindValue(p, value), nil
		case ref.FilterOperatorNeq:
			// NEQ also matches rows where the value is empty (COL§3).
			return "(p.title <> " + b.bindValue(p, value) + " OR p.title = '')", nil
		case ref.FilterOperatorContains:
			return "p.title ILIKE " + b.likeArg("%"+likeEscape(asText(p, value))+"%"), nil
		case ref.FilterOperatorNotContains:
			return "(p.title NOT ILIKE " + b.likeArg("%"+likeEscape(asText(p, value))+"%") + ")", nil
		case ref.FilterOperatorStartsWith:
			return "p.title ILIKE " + b.likeArg(likeEscape(asText(p, value))+"%"), nil
		}
	}

	// Property access: the key is a bind parameter when an expression needs
	// it (COL§4 rule 3). Containment comparisons embed the key in the JSON
	// parameter instead, so they never bind it separately.
	switch op {
	case ref.FilterOperatorIsEmpty:
		return b.isEmptyExpr(p, key), nil
	case ref.FilterOperatorIsNotEmpty:
		return "NOT " + b.isEmptyExpr(p, key), nil
	case ref.FilterOperatorEq, ref.FilterOperatorNeq:
		sql, err := b.scalarCompare(p, key, op, value)
		if err != nil {
			return "", err
		}
		if op == ref.FilterOperatorNeq {
			// NEQ also matches rows where the value is empty (COL§3).
			return "(" + sql + " IS NOT TRUE OR " + b.isEmptyExpr(p, key) + ")", nil
		}
		return sql, nil
	case ref.FilterOperatorGt, ref.FilterOperatorGte, ref.FilterOperatorLt, ref.FilterOperatorLte:
		return b.rangeCompare(p, key, op, value)
	case ref.FilterOperatorContains:
		return b.contains(p, key, value)
	case ref.FilterOperatorNotContains:
		sql, err := b.contains(p, key, value)
		if err != nil {
			return "", err
		}
		// NOT_CONTAINS also matches empty rows (COL§3).
		return "(NOT " + sql + " OR " + b.isEmptyExpr(p, key) + ")", nil
	case ref.FilterOperatorStartsWith:
		return fmt.Sprintf("p.properties ->> %s ILIKE %s", b.key(key),
			b.likeArg(likeEscape(asText(p, value))+"%")), nil
	case ref.FilterOperatorIn:
		return b.multiCompare(p, key, value, false)
	case ref.FilterOperatorNotIn:
		return b.multiCompare(p, key, value, true)
	}
	return "", compileErrf("op %s is not compiled", op)
}

// scalarCompare compiles EQ/NEQ for a scalar type. Equality uses containment
// (COL§4 rule 4); CHECKBOX compares the boolean directly.
func (b *builder) scalarCompare(p Property, key string, op ref.FilterOperator, value any) (string, error) {
	switch p.Type {
	case ref.PropertyTypeNumber:
		num, ok := jsonNumber(value)
		if !ok {
			return "", compileErrf("%s compares against numbers", p.Type)
		}
		obj := b.bind(jsonObj(p.Key, num))
		return fmt.Sprintf("p.properties @> %s::jsonb", obj), nil
	case ref.PropertyTypeCheckbox:
		truthy, ok := value.(bool)
		if !ok {
			return "", compileErrf("CHECKBOX EQ compares against true or false")
		}
		k := b.key(key)
		if truthy {
			return fmt.Sprintf("p.properties -> %s = 'true'::jsonb", k), nil
		}
		// EQ false also matches a missing value (COL§3).
		return fmt.Sprintf("(NOT (p.properties ? %s) OR p.properties -> %s = 'false'::jsonb)", k, k), nil
	case ref.PropertyTypeDate:
		// DATE equality resolves TODAY tokens and compares guarded dates:
		// a stored RFC datetime must equal its date (COL§2.1), which raw
		// containment cannot express.
		date, err := b.dateValue(p, value)
		if err != nil {
			return "", err
		}
		k := b.key(key)
		expr := fmt.Sprintf(
			"CASE WHEN substring(p.properties ->> %s, 1, 10) ~ '^\\d{4}-\\d{2}-\\d{2}$' AND pg_input_is_valid(substring(p.properties ->> %s, 1, 10), 'date') THEN substring(p.properties ->> %s, 1, 10)::date END",
			k, k, k)
		if op == ref.FilterOperatorNeq {
			return fmt.Sprintf("(%s IS DISTINCT FROM %s::date)", expr, b.bind(date)), nil
		}
		return fmt.Sprintf("%s = %s::date", expr, b.bind(date)), nil
	default:
		return b.containment(p, key, value)
	}
}

// rangeCompare compiles GT/GTE/LT/LTE with the guarded casts of COL§4
// rule 4: numbers via CASE on jsonb_typeof, dates via the 10-character
// prefix check plus pg_input_is_valid.
func (b *builder) rangeCompare(p Property, key string, op ref.FilterOperator, value any) (string, error) {
	sqlOp := map[ref.FilterOperator]string{
		ref.FilterOperatorGt: ">", ref.FilterOperatorGte: ">=",
		ref.FilterOperatorLt: "<", ref.FilterOperatorLte: "<=",
	}[op]
	k := b.key(key)
	switch p.Type {
	case ref.PropertyTypeNumber:
		num, ok := jsonNumber(value)
		if !ok {
			return "", compileErrf("%s compares against numbers", p.Type)
		}
		return fmt.Sprintf(
			"CASE WHEN jsonb_typeof(p.properties -> %s) = 'number' THEN (p.properties ->> %s)::numeric END %s %s",
			k, k, sqlOp, b.bind(num)), nil
	case ref.PropertyTypeDate:
		date, err := b.dateValue(p, value)
		if err != nil {
			return "", err
		}
		expr := fmt.Sprintf(
			"CASE WHEN substring(p.properties ->> %s, 1, 10) ~ '^\\d{4}-\\d{2}-\\d{2}$' AND pg_input_is_valid(substring(p.properties ->> %s, 1, 10), 'date') THEN substring(p.properties ->> %s, 1, 10)::date END",
			k, k, k)
		return fmt.Sprintf("%s %s %s::date", expr, sqlOp, b.bind(date)), nil
	}
	return "", compileErrf("%s does not support %s", p.Type, op)
}

// contains compiles CONTAINS: text types match a case-insensitive substring,
// MULTI_SELECT and the option types use containment, PAGE_LINK matches the
// uuid inside the stored text.
func (b *builder) contains(p Property, key string, value any) (string, error) {
	switch p.Type {
	case ref.PropertyTypeText, ref.PropertyTypeUrl:
		return fmt.Sprintf("p.properties ->> %s ILIKE %s", b.key(key),
			b.likeArg("%"+likeEscape(asText(p, value))+"%")), nil
	case ref.PropertyTypeMultiSelect, ref.PropertyTypeSelect, ref.PropertyTypeStatus, ref.PropertyTypePerson:
		return b.containment(p, key, value)
	case ref.PropertyTypePageLink:
		// PAGE_LINK values are stored as "[[Title|uuid]]" strings (or a
		// list of them); a CONTAINS value is a page uuid matched inside
		// the stored text (COL§2.1).
		return fmt.Sprintf("position(%s in coalesce(p.properties ->> %s, '')) > 0",
			b.bind(asText(p, value)), b.key(key)), nil
	}
	return "", compileErrf("%s does not support CONTAINS", p.Type)
}

// multiCompare compiles IN (any of) and NOT_IN (none of).
func (b *builder) multiCompare(p Property, key string, value any, negate bool) (string, error) {
	list, ok := value.([]any)
	if !ok || len(list) == 0 {
		return "", compileErrf("%s takes a non-empty array value", ref.FilterOperatorIn)
	}
	parts := make([]string, 0, len(list))
	for _, v := range list {
		sql, err := b.contains(p, key, v)
		if err != nil {
			return "", err
		}
		if negate {
			parts = append(parts, "NOT "+sql)
		} else {
			parts = append(parts, sql)
		}
	}
	joiner := " OR "
	if negate {
		joiner = " AND "
	}
	// NOT_IN also matches rows where the value is empty (COL§3).
	if negate {
		return "(" + strings.Join(parts, joiner) + " OR " + b.isEmptyExpr(p, key) + ")", nil
	}
	return "(" + strings.Join(parts, joiner) + ")", nil
}

// containment builds the jsonb containment `p.properties @> {"key": value}`
// with the JSON built in Go and bound as one parameter (COL§4 rule 4): the
// jsonb_path_ops index supports containment. A MULTI_SELECT or PERSON value
// may be stored as a scalar or a list (COL§2.1), and jsonb containment only
// matches values of the same shape, so both shapes are accepted.
func (b *builder) containment(p Property, key string, value any) (string, error) {
	switch v := value.(type) {
	case string:
		return b.containOne(p, key, v), nil
	case []any:
		// A list request value matches when any entry matches.
		parts := make([]string, 0, len(v))
		for _, entry := range v {
			s, ok := entry.(string)
			if !ok {
				return "", compileErrf("%s values must be strings", p.Type)
			}
			parts = append(parts, b.containOne(p, key, s))
		}
		return "(" + strings.Join(parts, " OR ") + ")", nil
	default:
		return "", compileErrf("%s values must be strings", p.Type)
	}
}

func (b *builder) containOne(p Property, key, value string) string {
	if p.Type == ref.PropertyTypeMultiSelect || p.Type == ref.PropertyTypePerson {
		return fmt.Sprintf("(p.properties @> %s::jsonb OR p.properties @> %s::jsonb)",
			b.bind(jsonObj(key, value)), b.bind(jsonObj(key, []any{value})))
	}
	return fmt.Sprintf("p.properties @> %s::jsonb", b.bind(jsonObj(key, value)))
}

// isEmptyExpr is IS_EMPTY (COL§4 rule 5): key missing, JSON null, empty
// string, or empty array.
func (b *builder) isEmptyExpr(p Property, key string) string {
	k := b.key(key)
	return fmt.Sprintf(
		"(NOT (p.properties ? %s) OR p.properties -> %s = 'null'::jsonb OR p.properties ->> %s = '' OR p.properties -> %s = '[]'::jsonb)",
		k, k, k, k)
}

// dateValue validates a DATE comparison value: YYYY-MM-DD or a relative
// token evaluated in the viewer's time zone (COL§3).
func (b *builder) dateValue(p Property, value any) (string, error) {
	s, ok := value.(string)
	if !ok {
		return "", compileErrf("%s compares against date strings", p.Type)
	}
	if dateTokenPattern.MatchString(s) {
		if b.tz == nil {
			b.tz = time.UTC
		}
		d := time.Now().In(b.tz)
		if len(s) > len("TODAY") {
			n, err := strconv.Atoi(s[len("TODAY")+1:])
			if err != nil {
				return "", compileErrf("bad date token %q", s)
			}
			if s[len("TODAY")] == '-' {
				n = -n
			}
			d = d.AddDate(0, 0, n)
		}
		return d.Format("2006-01-02"), nil
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return "", compileErrf("%s compares against YYYY-MM-DD or TODAY tokens", p.Type)
	}
	return s, nil
}

// --- ordering and keyset pagination (COL§3, COL§4 rule 6) ---

// sortExpr renders one sort key's ORDER BY expression. Empty and invalid
// values come out NULL — ” for strings, [] or missing lists, wrong JSON types
// (COL§2.1) — and sort last in both directions (COL§3, R6-F30). The cursor
// values of SortValues mirror these expressions exactly.
func (b *builder) sortExpr(key string) (Property, string, error) {
	p, ok := b.prop(key)
	if !ok {
		return Property{}, "", compileErrf("sort: unknown property %q", key)
	}
	if key == "title" { // an empty title sorts like every other empty value.
		return p, "NULLIF(p.title, '')", nil
	}
	k := b.key(key) // bind once; the CASE reuses the parameter.
	switch p.Type {
	case ref.PropertyTypeNumber:
		return p, fmt.Sprintf(
			"CASE WHEN jsonb_typeof(p.properties -> %s) = 'number' THEN (p.properties ->> %s)::numeric END", k, k), nil
	case ref.PropertyTypeDate:
		return p, fmt.Sprintf(
			"CASE WHEN substring(p.properties ->> %s, 1, 10) ~ '^\\d{4}-\\d{2}-\\d{2}$' AND pg_input_is_valid(substring(p.properties ->> %s, 1, 10), 'date') THEN substring(p.properties ->> %s, 1, 10)::date END", k, k, k), nil
	case ref.PropertyTypeText, ref.PropertyTypeUrl: // TEXT and URL share this rule.
		return p, fmt.Sprintf(
			"CASE WHEN jsonb_typeof(p.properties -> %s) = 'string' AND p.properties ->> %s <> '' THEN p.properties ->> %s END", k, k, k), nil
	case ref.PropertyTypeCheckbox:
		return p, fmt.Sprintf(
			"CASE WHEN jsonb_typeof(p.properties -> %s) = 'boolean' THEN p.properties ->> %s END", k, k), nil
	case ref.PropertyTypeMultiSelect:
		return p, fmt.Sprintf(
			"CASE WHEN jsonb_typeof(p.properties -> %s) = 'array' AND p.properties -> %s <> '[]'::jsonb THEN "+
				"(SELECT string_agg(e.val, ', ' ORDER BY e.ord) FROM jsonb_array_elements_text(p.properties -> %s) WITH ORDINALITY AS e(val, ord)) END", k, k, k), nil
	default: // SELECT, STATUS and PERSON share the string rule.
		return p, fmt.Sprintf(
			"CASE WHEN jsonb_typeof(p.properties -> %s) = 'string' AND p.properties ->> %s <> '' THEN p.properties ->> %s END", k, k, k), nil
	}
}

func (b *builder) orderBy(sortKeys []ViewSort) (string, error) {
	parts := make([]string, 0, len(sortKeys))
	for _, s := range sortKeys {
		_, expr, err := b.sortExpr(s.Property)
		if err != nil {
			return "", err
		}
		dir := "ASC"
		if s.Direction == ref.SortDirectionDesc {
			dir = "DESC"
		}
		parts = append(parts, expr+" "+dir+" NULLS LAST")
	}
	return strings.Join(parts, ", "), nil
}

// keysetPredicate compiles the pagination condition for the sort tuple
// (COL§4 rule 6): rows after the cursor's (sort values…, position, id).
// Without sort keys the tuple is just (position, id), so an unsorted view
// pages over its default order. NULLs sort last in both directions, so each
// key compares a null flag first: 0 when the cursor value is present, 1 when
// it is not.
func (b *builder) keysetPredicate(sortKeys []ViewSort, cursorRaw []byte) (string, error) {
	cursor, err := DecodeCursor(cursorRaw)
	if err != nil {
		return "", err
	}
	if len(cursor) == 0 {
		return "", nil // no cursor: the first page
	}
	if len(sortKeys) == 0 {
		if len(cursor) != 2 {
			return "", fmt.Errorf("cursor does not match the view's sort keys")
		}
		return "(p.position, p.id) > (" + b.bind(cursor[0]) + ", " +
			b.bind(cursor[1]) + "::uuid)", nil
	}
	if len(cursor) != len(sortKeys)+2 {
		return "", fmt.Errorf("cursor does not match the view's sort keys")
	}
	specs := make([]keySpec, 0, len(sortKeys))
	for i, s := range sortKeys {
		p, expr, err := b.sortExpr(s.Property)
		if err != nil {
			return "", err
		}
		v := cursor[i]
		spec := keySpec{p: p, expr: expr, cvalue: v, desc: s.Direction == ref.SortDirectionDesc}
		spec.isNull = v == nil
		if spec.isNull {
			// A null cursor value needs no typed bind; the flag branch
			// below never compares it.
			spec.cvalue = nil
		} else {
			spec.cvalue = b.sortArg(p, v)
		}
		specs = append(specs, spec)
	}
	posID := fmt.Sprintf("(p.position, p.id) > (%s, %s::uuid)",
		b.bind(cursor[len(cursor)-2]), b.bind(cursor[len(cursor)-1]))
	return b.lexAfter(specs, 0, posID), nil
}

// keySpec is one compiled sort key of the keyset predicate.
type keySpec struct {
	p      Property
	expr   string
	cvalue any
	isNull bool // the cursor value is SQL NULL
	desc   bool // ORDER BY … DESC for this key
}

// lexAfter builds the lexicographic "after the cursor" predicate for sort
// keys from index i on; tail is the predicate for everything after. The row's
// null flag compares strictly greater (nulls sort last in both directions),
// then the values compare with > for ASC and < for DESC, or equal into the
// tail. When both sides are null only the tail continues.
func (b *builder) lexAfter(specs []keySpec, i int, tail string) string {
	spec := specs[i]
	flag := "(CASE WHEN " + spec.expr + " IS NULL THEN 1 ELSE 0 END)"
	flagParam := b.bind(boolToInt(spec.isNull)) // the cursor's null flag: 0 or 1
	rest := tail
	if i+1 < len(specs) {
		rest = b.lexAfter(specs, i+1, tail)
	}
	nullBranch := fmt.Sprintf("(%s = 1 AND %s = 1 AND %s)", flag, flagParam, rest)
	if spec.isNull {
		return fmt.Sprintf("(%s > %s OR %s)", flag, flagParam, nullBranch)
	}
	valueParam := b.bind(spec.cvalue)
	op := ">"
	if spec.desc {
		op = "<" // DESC walks downward; nulls still come last via the flag
	}
	compare := fmt.Sprintf(
		"((%s %s %s) OR (%s IS NOT DISTINCT FROM %s AND %s))",
		spec.expr, op, valueParam, spec.expr, valueParam, rest)
	return fmt.Sprintf("(%s > %s OR (%s = 0 AND %s = 0 AND %s) OR %s)",
		flag, flagParam, flag, flagParam, compare, nullBranch)
}

// sortArg converts a cursor value to the Go type the sort expression
// compares against.
func (b *builder) sortArg(p Property, v any) any {
	switch p.Type {
	case ref.PropertyTypeNumber:
		if n, ok := jsonNumber(v); ok {
			return n
		}
		return v
	default:
		if s, ok := v.(string); ok {
			return s
		}
		return fmt.Sprint(v)
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// --- cursors ---

// EncodeCursor renders a keyset cursor: the sort values followed by the
// row's position and id, as base64url-encoded JSON.
func EncodeCursor(values ...any) ([]byte, error) {
	raw, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("encode cursor: %w", err)
	}
	out := make([]byte, base64.URLEncoding.EncodedLen(len(raw)))
	base64.URLEncoding.Encode(out, raw)
	return out, nil
}

// DecodeCursor is EncodeCursor's inverse.
func DecodeCursor(raw []byte) ([]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	size := base64.URLEncoding.DecodedLen(len(raw))
	buf := make([]byte, size)
	n, err := base64.URLEncoding.Decode(buf, raw)
	if err != nil {
		return nil, fmt.Errorf("decode cursor: %w", err)
	}
	var values []any
	if err := json.Unmarshal(buf[:n], &values); err != nil {
		return nil, fmt.Errorf("decode cursor: %w", err)
	}
	return values, nil
}

var cursorDatePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// SortValues computes a row's keyset cursor: the sort-relevant value of each
// sort key — nil when the value is missing or does not match the type, so
// the NULL comparisons of the keyset predicate apply — followed by the row's
// position and id. The values mirror the sort expressions of COL§4 rule 4
// exactly, so the next page continues after this row. Without sort keys the
// cursor is just (position, id), matching the default order (COL§4 rule 6).
func SortValues(def ViewDefinition, schema Schema, properties map[string]any, title, position, rowID string) ([]any, error) {
	if len(def.Sort) == 0 {
		return []any{position, rowID}, nil
	}
	b := newBuilder(schema, nil)
	values := make([]any, 0, len(def.Sort)+2)
	for _, s := range def.Sort {
		p, ok := b.prop(s.Property)
		if !ok {
			return nil, compileErrf("sort: unknown property %q", s.Property)
		}
		raw := properties[s.Property]
		if s.Property == "title" {
			raw = title
		}
		values = append(values, cursorValue(p, raw))
	}
	return append(values, position, rowID), nil
}

// cursorValue renders one stored value the way sortExpr sees it (R6-F30):
// a NUMBER by its JSON number, a DATE by its valid first 10 characters; TEXT,
// URL and the option types need a non-empty string; CHECKBOX needs a boolean;
// MULTI_SELECT needs a non-empty list, joined with ", ". Anything else is nil
// (SQL NULL), matching the CASE expressions exactly.
func cursorValue(p Property, raw any) any {
	switch p.Type {
	case ref.PropertyTypeNumber:
		if _, ok := jsonNumber(raw); ok {
			return raw
		}
		return nil
	case ref.PropertyTypeDate:
		s, ok := raw.(string)
		if !ok {
			return nil
		}
		if len(s) > 10 {
			s = s[:10]
		}
		if !cursorDatePattern.MatchString(s) {
			return nil
		}
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return nil
		}
		return s
	case ref.PropertyTypeText, ref.PropertyTypeUrl:
		if s, ok := raw.(string); ok && s != "" { // only a non-empty string sorts.
			return s
		}
		return nil
	case ref.PropertyTypeCheckbox:
		if b, ok := raw.(bool); ok { // the expression renders it as 'true'/'false'.
			return strconv.FormatBool(b)
		}
		return nil
	case ref.PropertyTypeMultiSelect:
		list, ok := raw.([]any)
		if !ok || len(list) == 0 { // empty and missing lists are NULL.
			return nil
		}
		parts := make([]string, 0, len(list)) // mirror jsonb_array_elements_text.
		for _, entry := range list {
			switch v := entry.(type) { // nested values render NULL and are skipped.
			case string:
				parts = append(parts, v)
			case float64:
				parts = append(parts, numberString(v))
			case bool:
				parts = append(parts, strconv.FormatBool(v))
			}
		}
		if len(parts) == 0 { // every entry was NULL: the aggregate is NULL too.
			return nil
		}
		return strings.Join(parts, ", ") // exactly like string_agg(e.val, ', ').
	default: // SELECT, STATUS and PERSON share the text rule.
		if s, ok := raw.(string); ok && s != "" {
			return s
		}
		return nil
	}
}

// --- small helpers ---

func indexProps(s Schema) map[string]Property {
	out := map[string]Property{}
	for _, p := range s.Properties {
		out[p.Key] = p
	}
	return out
}

// jsonObj builds the containment object {"key": value} with Go's JSON
// encoder, then it is bound as one parameter (COL§4 rule 4).
func jsonObj(key string, value any) []byte {
	raw, err := json.Marshal(map[string]any{key: value})
	if err != nil {
		// map[string]any with JSON-safe values cannot fail.
		return []byte("{}")
	}
	return raw
}

func jsonNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func asText(p Property, value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	return fmt.Sprint(value)
}

// likeEscape quotes the LIKE/ILIKE wildcards so a user value is data.
func likeEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func (b *builder) likeArg(pattern string) string { return b.bind(pattern) }

func (b *builder) bindValue(p Property, value any) string {
	switch p.Type {
	case ref.PropertyTypeNumber:
		if n, ok := jsonNumber(value); ok {
			return b.bind(n)
		}
		return b.bind(asText(p, value))
	default:
		return b.bind(asText(p, value))
	}
}
