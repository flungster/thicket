// The rows API (specs/api.md §2.9, specs/collections.md §5): the query and
// groups endpoints. Queries run the compiled SQL of query.go inside a
// transaction with the 5 s statement timeout (COL§4 rule 7); rows are
// rendered with their invalid keys (COL§2.1) and the page links they carry.

package collection

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/frontmatter"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// DefaultQueryLimit is the page size of a query when the request names none
// (specs/api.md §1.7: default 50, max 200).
const DefaultQueryLimit = 50

// GroupSelection is the group a query narrows to (COL§3.1): Value nil is
// the "No value" group.
type GroupSelection struct {
	Value any
}

// QueryInput is a POST /collections/{pageId}/query body.
type QueryInput struct {
	// ViewID names the saved view; zero when the caller drives the view
	// from Definition alone.
	ViewID uuid.UUID
	// Definition overrides the saved view (unsaved UI changes).
	Definition json.RawMessage
	Group      *GroupSelection
	RowIDs     []uuid.UUID
	TimeZone   *time.Location
	Limit      int
	// Cursor is the base64url nextCursor of the previous page.
	Cursor string
}

// QueryResult is one keyset page of rows.
type QueryResult struct {
	Rows       []Row
	PageLinks  []PageLinkRef
	NextCursor string // empty on the last page
	Total      int
}

// Row is a collection row as the API renders it (COL§5).
type Row struct {
	ID         uuid.UUID
	Title      string
	Icon       *string
	Position   string
	Properties map[string]any
	Invalid    []string
	UpdatedAt  time.Time
	Version    int
}

// PageLinkRef is one PAGE_LINK value a response's rows carry: the title is
// nil when the caller cannot read the page or it is gone (COL§5).
type PageLinkRef struct {
	PageID uuid.UUID
	Title  *string
}

// GroupsInput is a POST /collections/{pageId}/groups body.
type GroupsInput struct {
	ViewID     uuid.UUID
	Definition json.RawMessage
	TimeZone   *time.Location
}

// CreateRowInput is a POST /collections/{pageId}/rows body: a new row as a
// child page of the collection. Properties are stored as the row's
// front-matter; values the client prefilled from the view's filter (COL§3.3)
// arrive here like any other.
type CreateRowInput struct {
	Title      string
	Properties map[string]any
}

// CreateRow inserts a child page of the collection and returns the row as
// the API renders it (COL§5).
func (s *Service) CreateRow(ctx context.Context, actor auth.User, pageID uuid.UUID, in CreateRowInput) (Row, error) {
	q := db.New(s.pool)
	coll, err := s.loadWritable(ctx, q, actor, pageID)
	if err != nil {
		return Row{}, err
	}
	schemaRow, err := s.loadSchema(ctx, q, actor, pageID) // check the schema first...
	if err != nil {                                       // ... so a plain page 404s with no child left behind (R6-F27).
		return Row{}, err
	}
	schema, err := ParseSchema(schemaRow.Schema)
	if err != nil {
		return Row{}, fmt.Errorf("stored schema is invalid: %w", err)
	}
	fm := ""
	if len(in.Properties) > 0 {
		built, err := frontmatter.Patch("", in.Properties, nil)
		if err != nil {
			return Row{}, validation.Errors{"properties": err.Error()}
		}
		fm = built
	}
	created, err := s.pages.Create(ctx, actor, page.CreateInput{
		SpaceID:        pgutil.FromUUID(coll.SpaceID),
		ParentID:       &pageID,
		Title:          in.Title,
		FrontmatterRaw: fm,
	})
	if err != nil {
		return Row{}, err
	}
	var icon pgtype.Text // render with the schema loaded above; no second read.
	if created.Icon != nil {
		icon = pgutil.Text(*created.Icon)
	}
	return renderRow(schema, pageRow{
		id:         pgutil.UUID(created.ID),
		title:      created.Title,
		icon:       icon,
		position:   created.Position,
		properties: created.Properties,
		updatedAt:  created.UpdatedAt,
		version:    created.Version,
	})
}

// GroupItem is one group with its true total (COL§3.1). Value nil is the
// "No value" group.
type GroupItem struct {
	Value *string
	Total int
}

// Query returns one keyset page of the view's rows, the page links they
// carry and the view's total.
func (s *Service) Query(ctx context.Context, actor auth.User, pageID uuid.UUID, in QueryInput) (QueryResult, error) {
	q := db.New(s.pool)
	schemaRow, err := s.loadSchema(ctx, q, actor, pageID)
	if err != nil {
		return QueryResult{}, err
	}
	schema, def, err := s.resolveDefinition(ctx, q, actor, pageID, schemaRow, in.ViewID, in.Definition)
	if err != nil {
		return QueryResult{}, err
	}
	opts, err := s.queryOpts(schema, def, pageID, in)
	if err != nil {
		return QueryResult{}, err
	}

	limit := in.Limit
	if limit <= 0 {
		limit = DefaultQueryLimit
	}
	if limit > rowsQueryLimitCap {
		limit = rowsQueryLimitCap
	}
	// One row more than asked for tells whether another page follows; the
	// compiler allows up to limit+1 (201) for this over-fetch.
	fetch := limit + 1

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return QueryResult{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setQueryTimeout(ctx, tx); err != nil {
		return QueryResult{}, err
	}

	rowsOpts := opts
	rowsOpts.Limit = fetch
	rowsQuery, err := BuildRowsQuery(def, schema, rowsOpts)
	if err != nil {
		return QueryResult{}, compileError(err)
	}
	pageRows, err := runPageQuery(ctx, tx, rowsQuery)
	if err != nil {
		return QueryResult{}, err
	}

	countQuery, err := BuildCountQuery(def, schema, opts)
	if err != nil {
		return QueryResult{}, compileError(err)
	}
	var total int
	if err := tx.QueryRow(ctx, countQuery.SQL, countQuery.Args...).Scan(&total); err != nil {
		return QueryResult{}, fmt.Errorf("count rows: %w", err)
	}

	result := QueryResult{Total: total}
	hasMore := len(pageRows) > limit
	if hasMore {
		pageRows = pageRows[:limit]
	}
	result.Rows = make([]Row, 0, len(pageRows))
	links := map[uuid.UUID]struct{}{}
	for _, row := range pageRows {
		rendered, err := renderRow(schema, row)
		if err != nil {
			return QueryResult{}, err
		}
		result.Rows = append(result.Rows, rendered)
		collectPageLinks(schema, rendered, links)
	}
	if hasMore {
		last := pageRows[len(pageRows)-1]
		cursor, err := SortValues(def, schema, last.properties, last.title, last.position,
			pgutil.FromUUID(last.id).String())
		if err != nil {
			return QueryResult{}, compileError(err)
		}
		encoded, err := EncodeCursor(cursor...)
		if err != nil {
			return QueryResult{}, err
		}
		result.NextCursor = string(encoded)
	}

	if err := tx.Commit(ctx); err != nil { // commit before resolving links, so the pool is not held open by them.
		return QueryResult{}, fmt.Errorf("commit: %w", err)
	}

	result.PageLinks, err = s.pageLinkRefs(ctx, q, actor, links)
	if err != nil {
		return QueryResult{}, err
	}
	return result, nil
}

// Groups returns the group totals of a grouped view in display order
// (COL§3.1): option order (the board's columnOrder on boards), then values
// that are not in the options, then "No value".
func (s *Service) Groups(ctx context.Context, actor auth.User, pageID uuid.UUID, in GroupsInput) ([]GroupItem, error) {
	q := db.New(s.pool)
	schemaRow, err := s.loadSchema(ctx, q, actor, pageID)
	if err != nil {
		return nil, err
	}
	schema, def, err := s.resolveDefinition(ctx, q, actor, pageID, schemaRow, in.ViewID, in.Definition)
	if err != nil {
		return nil, err
	}
	if def.GroupBy == nil {
		return nil, validation.Errors{"groupBy": "the view does not group"}
	}
	prop, ok := indexProps(schema)[*def.GroupBy]
	if !ok {
		return nil, validation.Errors{"groupBy": "unknown property"}
	}

	opts := QueryOpts{
		ParentID: pgutil.UUID(pageID),
		TZ:       in.TimeZone,
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := setQueryTimeout(ctx, tx); err != nil {
		return nil, err
	}
	totalsQuery, err := BuildGroupTotalsQuery(def, schema, opts)
	if err != nil {
		return nil, compileError(err)
	}
	rows, err := tx.Query(ctx, totalsQuery.SQL, totalsQuery.Args...)
	if err != nil {
		return nil, fmt.Errorf("group totals: %w", err)
	}
	items := []GroupItem{}
	for rows.Next() {
		var value pgtype.Text
		var total int
		if err := rows.Scan(&value, &total); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan group: %w", err)
		}
		item := GroupItem{Total: total}
		if value.Valid {
			v := value.String
			item.Value = &v
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("group totals: %w", err)
	}
	rows.Close()
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	orderGroups(items, prop, def)
	return items, nil
}

// resolveDefinition picks the view definition to run: the request's
// definition when given, otherwise the saved view's. A viewId must name a
// live view of this collection.
func (s *Service) resolveDefinition(ctx context.Context, q *db.Queries, actor auth.User, pageID uuid.UUID,
	schemaRow db.CollectionSchema, viewID uuid.UUID, definition json.RawMessage) (Schema, ViewDefinition, error) {
	doc, err := ParseSchema(schemaRow.Schema)
	if err != nil {
		return Schema{}, ViewDefinition{}, fmt.Errorf("stored schema is invalid: %w", err)
	}
	viewType := ref.ViewTypeTable
	raw := definition
	if viewID != (uuid.UUID{}) {
		row, err := q.GetLiveCollectionView(ctx, pgutil.UUID(viewID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return Schema{}, ViewDefinition{}, ErrNotFound
			}
			return Schema{}, ViewDefinition{}, fmt.Errorf("get view: %w", err)
		}
		if pgutil.FromUUID(row.CollectionPageID) != pageID {
			return Schema{}, ViewDefinition{}, ErrNotFound
		}
		viewType = row.ViewTypeKey
		if len(raw) == 0 {
			raw = row.Definition
		}
	}
	def, err := ParseViewDefinition(raw, viewType)
	if err != nil {
		return Schema{}, ViewDefinition{}, compileError(err)
	}
	return doc, def, nil
}

// queryOpts assembles the compiler options: the group as a condition and
// the request's row ids, time zone and cursor.
func (s *Service) queryOpts(schema Schema, def ViewDefinition, pageID uuid.UUID, in QueryInput) (QueryOpts, error) {
	opts := QueryOpts{
		ParentID: pgutil.UUID(pageID),
		TZ:       in.TimeZone,
		Cursor:   []byte(in.Cursor),
	}
	if len(in.Cursor) == 0 {
		opts.Cursor = nil
	}
	if in.Group != nil {
		if def.GroupBy == nil {
			return QueryOpts{}, validation.Errors{"group": "the view does not group"}
		}
		prop, ok := indexProps(schema)[*def.GroupBy]
		if !ok {
			return QueryOpts{}, validation.Errors{"group": "unknown property"}
		}
		value, err := groupValue(prop, in.Group.Value)
		if err != nil {
			return QueryOpts{}, err
		}
		opts.Group = &GroupCond{Key: *def.GroupBy, Value: value}
	}
	if len(in.RowIDs) > 0 {
		if len(in.RowIDs) > 200 {
			return QueryOpts{}, validation.Errors{"rowIds": "at most 200 rows"}
		}
		for _, id := range in.RowIDs {
			opts.RowIDs = append(opts.RowIDs, pgutil.UUID(id))
		}
	}
	return opts, nil
}

// groupValue coerces the request's group value to the compiler's: a
// CHECKBOX group is a bool ("true"/"false" strings included), anything else
// a string.
func groupValue(prop Property, value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	if prop.Type == ref.PropertyTypeCheckbox {
		switch v := value.(type) {
		case bool:
			return v, nil
		case string:
			switch v {
			case "true":
				return true, nil
			case "false":
				return false, nil
			}
		}
		return nil, validation.Errors{"group.value": "a checkbox group is true or false"}
	}
	if v, ok := value.(string); ok {
		return v, nil
	}
	return nil, validation.Errors{"group.value": "must be a string"}
}

// setQueryTimeout bounds one compiled query (COL§4 rule 7): the caller's
// transaction runs every statement under 5 s. The setting is local to that
// transaction (R6-F48: no raw SQL here).
func setQueryTimeout(ctx context.Context, tx pgx.Tx) error {
	if _, err := db.New(tx).SetStatementTimeout(ctx); err != nil {
		return fmt.Errorf("statement timeout: %w", err)
	}
	return nil
}

// compileError maps a compiler failure to the 400 envelope (COL§4 rule 1).
func compileError(err error) error {
	return validation.Errors{"view": err.Error()}
}

// pageRow is one scanned row page of a compiled query.
type pageRow struct {
	id         pgtype.UUID
	title      string
	icon       pgtype.Text
	position   string
	properties map[string]any
	updatedAt  time.Time
	version    int
}

// runPageQuery runs a compiled rows query and scans its pages.
func runPageQuery(ctx context.Context, tx pgx.Tx, q BuiltQuery) ([]pageRow, error) {
	rows, err := tx.Query(ctx, q.SQL, q.Args...)
	if err != nil {
		return nil, fmt.Errorf("query rows: %w", err)
	}
	defer rows.Close()
	pages := []pageRow{}
	for rows.Next() {
		var (
			row          pageRow
			rawProps     []byte
			createdAt    pgtype.Timestamptz
			deletedAt    pgtype.Timestamptz
			spaceID      pgtype.UUID
			parentID     pgtype.UUID
			frontmatter  string
			contentMD    string
			search       any
			createdBy    pgtype.UUID
			updatedBy    pgtype.UUID
			isCollection pgtype.Bool
		)
		// The compiled SQL selects p.*: every pages column, in table
		// order; only the row shape's fields are kept.
		err := rows.Scan(&row.id, &createdAt, &row.updatedAt, &deletedAt, &spaceID, &parentID,
			&row.position, &row.title, &row.icon, &frontmatter, &rawProps, &contentMD,
			&row.version, &search, &createdBy, &updatedBy, &isCollection)
		if err != nil {
			return nil, fmt.Errorf("scan row: %w", err)
		}
		if len(rawProps) > 0 {
			if err := json.Unmarshal(rawProps, &row.properties); err != nil {
				return nil, fmt.Errorf("parse properties: %w", err)
			}
		}
		pages = append(pages, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("query rows: %w", err)
	}
	return pages, nil
}

// renderRow turns a scanned page into the API row shape (COL§5): the stored
// properties as they are, plus the keys whose value does not match the
// schema (COL§2.1).
func renderRow(schema Schema, row pageRow) (Row, error) {
	rendered := Row{
		ID:         pgutil.FromUUID(row.id),
		Title:      row.title,
		Icon:       pgutil.TextPtr(row.icon),
		Position:   row.position,
		Properties: row.properties,
		Invalid:    []string{},
		UpdatedAt:  row.updatedAt,
		Version:    row.version,
	}
	if rendered.Properties == nil {
		rendered.Properties = map[string]any{}
	}
	for _, p := range schema.Properties {
		value, ok := rendered.Properties[p.Key]
		if !ok || value == nil {
			// Missing and null are empty, not invalid (COL§2.1).
			continue
		}
		if !validPropertyValue(p, value) {
			rendered.Invalid = append(rendered.Invalid, p.Key)
		}
	}
	return rendered, nil
}

// validPropertyValue applies the COL§2.1 type table to one stored value.
func validPropertyValue(p Property, value any) bool {
	switch p.Type {
	case ref.PropertyTypeNumber:
		_, ok := jsonNumber(value)
		return ok
	case ref.PropertyTypeDate:
		s, ok := value.(string)
		if !ok {
			return false
		}
		if cursorDatePattern.MatchString(s) {
			return true
		}
		_, err := time.Parse(time.RFC3339, s)
		return err == nil
	case ref.PropertyTypeCheckbox:
		_, ok := value.(bool)
		return ok
	case ref.PropertyTypeMultiSelect, ref.PropertyTypePerson, ref.PropertyTypePageLink:
		// A list of strings, or a single string as a one-element list.
		switch v := value.(type) {
		case string:
			return true
		case []any:
			for _, entry := range v {
				if _, ok := entry.(string); !ok {
					return false
				}
			}
			return true
		default:
			return false
		}
	default:
		// TEXT, URL, SELECT and STATUS store plain strings; unknown
		// option values stay valid and are shown greyed (COL§2.1).
		_, ok := value.(string)
		return ok
	}
}

// collectPageLinks gathers the page ids a row's PAGE_LINK values reference.
func collectPageLinks(schema Schema, row Row, into map[uuid.UUID]struct{}) {
	for _, p := range schema.Properties {
		if p.Type != ref.PropertyTypePageLink {
			continue
		}
		value, ok := row.Properties[p.Key]
		if !ok {
			continue
		}
		for _, entry := range pageLinkValues(value) {
			if id, ok := parsePageLink(entry); ok {
				into[id] = struct{}{}
			}
		}
	}
}

// pageLinkValues flattens a PAGE_LINK value into its stored strings.
func pageLinkValues(value any) []string {
	switch v := value.(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, entry := range v {
			if s, ok := entry.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// parsePageLink extracts the uuid of a "[[Title|uuid]]" value (COL§2.1).
func parsePageLink(value string) (uuid.UUID, bool) {
	start := strings.LastIndex(value, "|")
	if start < 0 {
		return uuid.Nil, false
	}
	id := strings.TrimSuffix(strings.TrimSpace(value[start+1:]), "]]")
	parsed, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, false
	}
	return parsed, true
}

// pageLinkRefs resolves the referenced pages: an entry for every referenced
// id, its title when the caller can read it, null otherwise (COL§5).
func (s *Service) pageLinkRefs(ctx context.Context, q *db.Queries, actor auth.User, links map[uuid.UUID]struct{}) ([]PageLinkRef, error) {
	refs := []PageLinkRef{}
	if len(links) == 0 {
		return refs, nil
	}
	ids := make([]pgtype.UUID, 0, len(links))
	for id := range links {
		ids = append(ids, pgutil.UUID(id))
	}
	slices.SortFunc(ids, func(a, b pgtype.UUID) int {
		return bytes.Compare(a.Bytes[:], b.Bytes[:])
	})
	rows, err := q.ListLivePageBriefsByIds(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("page link titles: %w", err)
	}
	titles := map[uuid.UUID]string{}
	for _, row := range rows {
		titles[pgutil.FromUUID(row.ID)] = row.Title
	}
	checker := authz.New(q, actor.ID, actor.Role == ref.UserRoleAdmin)
	for id := range links {
		link := PageLinkRef{PageID: id}
		title, known := titles[id]
		if known {
			readable, err := checker.CanReadPage(ctx, id)
			if err != nil {
				return nil, err
			}
			if readable {
				link.Title = &title
			}
		}
		refs = append(refs, link)
	}
	return refs, nil
}

// orderGroups puts the group totals in display order (COL§3.1, R6-F29):
// option values in their schema order — the board's columnOrder on boards —
// then other values alphabetically, then "No value". PERSON groups sort by
// username. CHECKBOX puts unchecked before checked.
func orderGroups(items []GroupItem, prop Property, def ViewDefinition) {
	less := func(i, j GroupItem) bool {
		if (i.Value == nil) != (j.Value == nil) { // "No value" always comes last.
			return j.Value == nil
		}
		if i.Value == nil { // both are "No value"; keep the stable query order.
			return false
		}
		a, b := *i.Value, *j.Value
		switch prop.Type {
		case ref.PropertyTypeCheckbox: // unchecked ("false") before checked.
			return a == "false" && b != "false"
		case ref.PropertyTypePerson: // usernames alphabetically (COL§3.1).
			return a < b
		default: // SELECT / STATUS: option order first, then alphabetical.
			order := optionValues(prop)
			if def.Board != nil && len(def.Board.ColumnOrder) > 0 {
				order = def.Board.ColumnOrder // boards reorder the columns (COL§3.1).
			}
			iA, iB := slices.Index(order, a), slices.Index(order, b)
			switch {
			case iA >= 0 && iB >= 0:
				return iA < iB
			case iA >= 0:
				return true // options come before values that are not in them.
			case iB >= 0:
				return false
			default:
				return a < b // then other values alphabetically.
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return less(items[i], items[j]) })
}

// optionValues lists a property's option values in their schema order.
func optionValues(prop Property) []string {
	out := make([]string, 0, len(prop.Options))
	for _, o := range prop.Options {
		out = append(out, o.Value)
	}
	return out
}
