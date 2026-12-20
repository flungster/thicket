# Spec — Collections (lightweight databases)

_Status: v1.0 · 2026-12-20. Design rationale: ADR-0008._

## 1. Model

- A **collection** is a page with `is_collection = true`, one live `collection_schemas` row and ≥ 1 live `collection_views` row.
- Its **rows** are its live child pages. A row's property values live in the row page's front-matter (`frontmatterRaw` → `properties`). The row's title is the page title.
- Converting a page with existing children makes those children rows; their existing front-matter keys that match property keys become values.
- A row page is a normal page: it has a body, links, history and can be opened full-page.

## 2. Schema JSON (`collection_schemas.schema`)

```json
{
  "properties": [
    { "key": "status", "name": "Status", "type": "STATUS",
      "options": [ { "value": "Todo", "color": "GRAY" }, { "value": "Doing", "color": "BLUE" }, { "value": "Done", "color": "GREEN" } ] },
    { "key": "due", "name": "Due", "type": "DATE" },
    { "key": "owner", "name": "Owner", "type": "PERSON" },
    { "key": "estimate", "name": "Estimate", "type": "NUMBER", "format": "INTEGER" },
    { "key": "tags", "name": "Tags", "type": "MULTI_SELECT", "options": [] },
    { "key": "related", "name": "Related", "type": "PAGE_LINK" }
  ]
}
```
- `key`: front-matter key, `^[a-z][a-z0-9_]{0,63}$`, unique, immutable after creation (renaming changes only `name`).
- `name`: display name, 1–100 chars, unique (case-insensitive).
- `type`: `ref_property_type` key. `options` only for `SELECT`, `MULTI_SELECT`, `STATUS`. Option `value` unique per property, 1–100 chars; `color` is a `ref_option_color` key.
- `NUMBER` optional `format`: `INTEGER` or `DECIMAL` (default `DECIMAL`). These two values are validated in code only; they are display hints, not persisted enumerations that drive behavior. Treat any other value as `DECIMAL`.
- Max 64 properties per collection.
- Removing a property from the schema **does not** touch row front-matter (data is preserved and simply no longer shown as a column).
- The reserved key `title` refers to the page title in views and filters. It is not a schema property.

### 2.1 Value encoding in front-matter

| Type | YAML value | Notes |
|---|---|---|
| `TEXT` | string | |
| `NUMBER` | number | |
| `SELECT`, `STATUS` | string (option value) | Unknown values are kept and shown greyed |
| `MULTI_SELECT` | list of strings | |
| `DATE` | `YYYY-MM-DD` or RFC 3339 datetime string | |
| `CHECKBOX` | boolean | Missing = false |
| `URL` | string | |
| `PERSON` | username string (or list of usernames) | |
| `PAGE_LINK` | string `"[[Title\|uuid]]"` (or list) | Recorded in `page_links` with kind `PROPERTY` only post-1.0; in v1.0 just stored |

Values that don't match the type are kept and shown as invalid (red outline) and sort last. Nothing is coerced or deleted on read.

### 2.2 Type changes
`PUT schema` with a changed `type` enqueues `COLLECTION_RETYPE` (payload: collection id, key, from, to). The job converts values that convert cleanly (e.g. `"3"` → `3`, `"true"` → `true`, string → one-element list) via the properties-patch path (front-matter edited in place, version bumped, **no** revision). Values that don't convert are left unchanged. The job result lists unconverted row ids.

## 3. View definition JSON (`collection_views.definition`)

```json
{
  "columns": [ { "key": "title", "width": 280 }, { "key": "status", "width": 140 }, { "key": "due" } ],
  "filter": { "and": [
      { "property": "status", "op": "NEQ", "value": "Done" },
      { "or": [ { "property": "owner", "op": "EQ", "value": "ann" }, { "property": "owner", "op": "IS_EMPTY" } ] }
  ] },
  "sort": [ { "property": "due", "direction": "ASC" }, { "property": "title", "direction": "ASC" } ],
  "groupBy": "status",
  "board": { "cardProperties": ["due", "owner"], "columnOrder": ["Todo", "Doing", "Done"], "hideEmptyGroups": false },
  "rowOrder": null
}
```
- `columns`: ordered visible properties (`TABLE`). Hidden = absent. `width` px, 60–800.
- `filter`: a tree. A node is either `{ "and": [nodes] }`, `{ "or": [nodes] }`, or a condition `{ property, op, value? }`. Max depth 3, max 20 conditions.
- `op` is a `ref_filter_operator` key. Allowed per type:

| Type | Operators |
|---|---|
| `TEXT`, `URL`, title | `EQ`, `NEQ`, `CONTAINS`, `NOT_CONTAINS`, `STARTS_WITH`, `IS_EMPTY`, `IS_NOT_EMPTY` |
| `NUMBER` | `EQ`, `NEQ`, `GT`, `GTE`, `LT`, `LTE`, `IS_EMPTY`, `IS_NOT_EMPTY` |
| `DATE` | `EQ`, `GT` (after), `GTE`, `LT` (before), `LTE`, `IS_EMPTY`, `IS_NOT_EMPTY` (value `YYYY-MM-DD`, or relative tokens `TODAY`, `TODAY-7`, `TODAY+30`) |
| `SELECT`, `STATUS`, `PERSON` | `EQ`, `NEQ`, `IN`, `NOT_IN`, `IS_EMPTY`, `IS_NOT_EMPTY` |
| `MULTI_SELECT` | `CONTAINS`, `NOT_CONTAINS`, `IN` (any of), `IS_EMPTY`, `IS_NOT_EMPTY` |
| `CHECKBOX` | `EQ` |
| `PAGE_LINK` | `CONTAINS` (page uuid), `IS_EMPTY`, `IS_NOT_EMPTY` |

- `sort`: up to 3 keys; `direction` is a `ref_sort_direction` key. Empty values sort last in both directions. A final tiebreak on `position` then `id` is always appended.
- `groupBy`: a `SELECT`/`STATUS`/`PERSON`/`CHECKBOX` property key, or absent. Required for `BOARD`.
- `board`: only for `BOARD` views.
- `rowOrder`: reserved; manual row order uses the row pages' `position` when `sort` is empty.

## 4. Query compiler (`apps/api/internal/collection/query.go`) [review]

The only place where SQL is built dynamically. Rules:
1. Input is the validated definition plus the schema. Every property key must exist in the schema (or be `title`) and every operator must be allowed for its type. Otherwise → 400 `VALIDATION_FAILED`.
2. Base: `FROM pages p WHERE p.parent_id = $1 AND p.deleted_at IS NULL`.
3. Property access: `p.properties -> $n` / `p.properties ->> $n` with the key passed **as a bind parameter**. Values are always bind parameters. The only identifiers ever interpolated are from a fixed Go map (`title` → `p.title`, `position` → `p.position`).
4. Typed comparisons: numbers via `(p.properties ->> $k)::numeric` guarded by `jsonb_typeof(p.properties -> $k) = 'number'`; dates via `CASE WHEN … ~ '^\d{4}-\d{2}-\d{2}' THEN (…)::date END`; multi-select `CONTAINS` via `p.properties -> $k ? $v`.
5. `IS_EMPTY`: key missing, JSON null, empty string, or empty array.
6. Keyset pagination on the sort tuple, encoded in the cursor.
7. Statement timeout 5 s (`SET LOCAL statement_timeout`).
8. Tests: table-driven tests for every type × operator, plus injection tests (keys and values containing quotes, `;`, `--`, `$1`) proving they are treated as data.

## 5. Rows API shape

```json
{ "id": "…", "title": "Replace switch", "icon": null, "position": "a3",
  "properties": { "status": "Doing", "due": "2027-01-20" },
  "invalid": ["estimate"], "updatedAt": "…", "version": 4 }
```

## 6. Board behavior

Dragging a card to another column = `PATCH /pages/{rowId}/properties` setting `groupBy` to the column value (or unsetting it for the "No value" column). Order within a column follows the view's `sort`. If there is none, it follows row `position`, and dropping between two cards also calls `/pages/{id}/move` to set the position.

## 7. CSV {#csv}

- **Export:** visible columns in view order; title first; multi-values joined with `, `; dates as stored.
- **Import / Notion type inference** (per column, over all non-empty values):
  1. all `true/false/yes/no` → `CHECKBOX`;
  2. all numbers → `NUMBER`;
  3. all ISO dates or `Month D, YYYY` → `DATE` (normalized to `YYYY-MM-DD`);
  4. all URLs → `URL`;
  5. ≤ 20 distinct values and contains `, ` separators → `MULTI_SELECT`;
  6. ≤ 20 distinct values → `SELECT`;
  7. otherwise `TEXT`.
  A column named `Status` (case-insensitive) with ≤ 10 distinct values → `STATUS`.

## 8. Limits and performance

- Max rows per collection: 50,000 (soft; warn in UI over 10,000).
- Target: query over 5,000 rows with 2 filters + 1 sort in < 300 ms p95 on a Raspberry Pi 5-class machine.
- The web grid is virtualized (TanStack Virtual) and fetches pages of 200 rows.
