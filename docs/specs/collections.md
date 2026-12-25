# Spec — Collections (lightweight databases)

_Status: v1.1 · 2026-12-24. Design rationale: ADR-0008; M5 decisions: Q-029._

## 1. Model

- A **collection** is a page with `is_collection = true`, one live `collection_schemas` row and ≥ 1 live `collection_views` row.
- Its **rows** are its live child pages. A row's property values live in the row page's front-matter (`frontmatterRaw` → `properties`). The row's title is the page title.
- Converting a page with existing children makes those children rows; their existing front-matter keys that match property keys become values.
- A row page is a normal page: it has a body, links, history and can be opened full-page. It may have subpages of its own (these are not rows) and may itself be a collection.
- Moving a page into a collection makes it a row; moving it out makes it an ordinary page. Neither changes its front-matter.
- The collection page keeps its body, shown and edited above the views.
- **Turning back into a page** soft-deletes the schema and views and sets `is_collection = false`. Rows become ordinary subpages; their front-matter is untouched. Converting again starts with an empty schema and a new default view.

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
- `key`: front-matter key, `^[a-z][a-z0-9_]{0,63}$`, unique, immutable after creation (renaming changes only `name`). The client derives it from the name (lowercase, other characters → `_`, `_2`, `_3` on a clash, `property` if nothing usable is left). `title` and `thicket` are rejected.
- The key `tags` is allowed only with type `MULTI_SELECT`, and its type cannot be changed. The column shows and edits the page's real tags (`specs/markdown.md` §2.1). Its option values must be valid tag names (no whitespace, `,` or `#`; max 64 characters), and a single string counts as a one-element list.
- `name`: display name, 1–100 chars, unique (case-insensitive). `Title` and `thicket_id` are rejected (reserved for CSV headers, §7).
- `type`: `ref_property_type` key. `options` only for `SELECT`, `MULTI_SELECT`, `STATUS`. Option `value` unique per property, 1–100 chars, no commas (they separate values in CSV); `color` is a `ref_option_color` key.
- `NUMBER` optional `format`: `INTEGER` or `DECIMAL` (default `DECIMAL`). These two values are validated in code only; they are display hints, not persisted enumerations that drive behavior. Treat any other value as `DECIMAL`.
- `STATUS` behaves exactly like `SELECT`, except that the UI creates it with the options `Todo` (`GRAY`), `Doing` (`BLUE`) and `Done` (`GREEN`).
- Max 64 properties per collection.
- Removing a property from the schema **does not** touch row front-matter (data is preserved and simply no longer shown as a column). Adding a property with the same key shows the values again. Removing an option likewise leaves row values in place, shown greyed.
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
| `PERSON` | username string (or list of usernames) | The UI writes a single username, picked from the space's members. A list matches a filter if any entry matches, and groups under its first entry. |
| `PAGE_LINK` | string `"[[Title\|uuid]]"` (or list) | Recorded in `page_links` with kind `PROPERTY` only post-1.0; in v1.0 just stored: no backlinks, no rename propagation. The UI shows the target's current title, or "No access" if the caller cannot read it or it is gone. |

Values that don't match the type are kept and shown as invalid (red outline) and sort last. Nothing is coerced or deleted on read.

### 2.2 Type changes
`PUT schema` with a changed `type` enqueues `COLLECTION_RETYPE` (payload: collection id, key, from, to). The job converts values that convert cleanly (e.g. `"3"` → `3`, `"true"` → `true`, string → one-element list) via the properties-patch path (front-matter edited in place, version bumped, **no** revision). Values that don't convert are left unchanged. The job result has the converted and unconverted counts and up to 200 unconverted row ids; the UI reports them and links to those rows.

### 2.3 Option renames
`PUT schema` carries `optionRenames: [{ key, from, to }]`, because a rename cannot be told apart from a removal plus an addition. The schema and every saved view that uses the value (filters, `columnOrder`) change in the same transaction. A `COLLECTION_OPTION_RENAME` job then updates the rows via the properties-patch path (version bumped, **no** revision). Until it finishes, rows not yet reached show the old value greyed.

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

- `NEQ`, `NOT_CONTAINS` and `NOT_IN` also match rows where the value is empty. `CHECKBOX` `EQ false` also matches a missing value.
- `TODAY` is the current date in the time zone sent with the query (the viewer's); UTC if none is sent.
- `sort`: up to 3 keys; `direction` is a `ref_sort_direction` key. Empty and invalid values sort last in both directions. A final tiebreak on `position` then `id` is always appended.
- `groupBy`: a `SELECT`/`STATUS`/`PERSON`/`CHECKBOX` property key, or absent. Required for `BOARD`.
- `board`: only for `BOARD` views.
- `rowOrder`: reserved; manual row order uses the row pages' `position` when `sort` is empty. There is one manual order per collection, shared by all its views.
- A view's type is fixed when it is created. New views are placed last; reordering views is not in v1.0.

### 3.1 Groups
- Each group is loaded separately, 50 rows at a time, and shows its true total from the start.
- Order: option order (`columnOrder` on boards), then values that are not in the options, then "No value" (which includes invalid values). `PERSON` groups are ordered by username. `CHECKBOX` has two groups, unchecked and checked.

### 3.2 Saving changes
- Filter, sort and group changes are local until an editor chooses "Save to view"; "Reset" drops them, and so does a reload.
- Column width, order and visibility are saved to the view at once for editors.
- Viewers can change all of these for themselves; nothing is saved.

### 3.3 New and edited rows under a filter
- A new row takes its values from the view's filter where that gives one clear value: `EQ` conditions (`CONTAINS` for `MULTI_SELECT`) that must all hold. Conditions under an `or` and relative dates are ignored. A row added in a group or board column takes that group's value.
- A new or edited row that does not match the filter stays where it is until a reload or a view change, with the note "This row doesn't match the current filter".

## 4. Query compiler (`apps/api/internal/collection/query.go`) [review]

The only place where SQL is built dynamically. Rules:
1. Input is the validated definition plus the schema. Every property key must exist in the schema (or be `title`) and every operator must be allowed for its type. Otherwise → 400 `VALIDATION_FAILED`.
2. Base: `FROM pages p WHERE p.parent_id = $1 AND p.deleted_at IS NULL`.
3. Property access: `p.properties -> $n` / `p.properties ->> $n` with the key passed **as a bind parameter**. Values are always bind parameters. The only identifiers ever interpolated are from a fixed Go map (`title` → `p.title`, `position` → `p.position`).
4. Typed comparisons. Equality and multi-select `CONTAINS` use containment, `p.properties @> $json`, with the JSON built in Go and bound as one parameter: the `jsonb_path_ops` index supports neither `?` nor `->>` comparisons. Casts are guarded by `CASE`, never by `AND` (Postgres may reorder it): numbers when `jsonb_typeof(p.properties -> $k) = 'number'`; dates on the first 10 characters, when they match `^\d{4}-\d{2}-\d{2}$` and `pg_input_is_valid(…, 'date')`, so a value like `2027-13-45` is invalid instead of failing the query.
5. `IS_EMPTY`: key missing, JSON null, empty string, or empty array.
6. Keyset pagination on the sort tuple, encoded in the cursor.
7. Statement timeout 5 s (`SET LOCAL statement_timeout`).
8. Tests: table-driven tests for every type × operator, plus injection tests (keys and values containing quotes, `;`, `--`, `$1`) proving they are treated as data, and rows holding invalid numbers and dates.
9. Group totals and the rows of one group use the same compiler, with the group added as a condition.

## 5. Rows API shape

```json
{ "id": "…", "title": "Replace switch", "icon": null, "position": "a3",
  "properties": { "status": "Doing", "due": "2027-01-20" },
  "invalid": ["estimate"], "updatedAt": "…", "version": 4 }
```
Responses that contain rows also carry `pageLinks: [{ pageId, title }]` for the `PAGE_LINK` values in them; `title` is `null` when the caller cannot read the page or it is gone.

## 6. Manual order and board behavior

In a view without a `sort`, editors can drag rows (table) and cards (board) to reorder them, which calls `/pages/{id}/move`. With a `sort`, reordering is off; cards can still move between columns.

Dragging a card to another column = `PATCH /pages/{rowId}/properties` setting `groupBy` to the column value (or unsetting it for the "No value" column). Order within a column follows the view's `sort`. If there is none, it follows row `position`, and dropping between two cards also calls `/pages/{id}/move` to set the position.

## 7. CSV {#csv}

- **Export:** all rows matching the view's filter, in its order. Columns: `thicket_id` (the row's page id), `Title`, then the visible columns in view order, headed by property name. Multi-values are joined with `, `. Other values are written as stored, including ones a spreadsheet would read as a formula.
- **Import columns:** headers match property names (case-insensitive). The title comes from `Title`, else from the first column that matches no property. Other unknown columns become new properties with an inferred type. Option values not yet in the schema are added. A cell that does not fit its column's type is stored as text, shown as invalid and listed in the report.
- **Import matching:** a line matches an existing row by `thicket_id`; without a match there, by title (case-insensitive), only if exactly one row has that title and no other line matches the same row. Every other line is a new row; unclear titles are listed in the preview and the report.
- **Import preview:** before anything is saved, the UI shows the number of lines, matches, new rows, unclear titles, values that will be cleared and new columns, and asks once per file: **Update matching rows** or **Create all as new**.
- **Updating a row:** columns missing from the file are left alone; a blank cell unsets the value; a blank title is ignored; the body is never touched. Each updated row gets its own revision (not coalesced).
- **Limits:** UTF-8 (BOM allowed), the normal upload size limit, and 50,000 lines.
- **Import / Notion type inference** (per column, over all non-empty values):
  1. all `true/false/yes/no` → `CHECKBOX`;
  2. all numbers → `NUMBER`;
  3. all ISO dates or `Month D, YYYY` → `DATE` (normalized to `YYYY-MM-DD`);
  4. all URLs → `URL`;
  5. ≤ 20 distinct values and contains `, ` separators → `MULTI_SELECT`;
  6. ≤ 20 distinct values → `SELECT`;
  7. otherwise `TEXT`.
  A column named `Status` (case-insensitive) with ≤ 10 distinct values → `STATUS`. A column named `tags` → `MULTI_SELECT` with key `tags`.

## 8. Limits and performance

- Max rows per collection: 50,000 (soft; warn in UI over 10,000).
- Target: query over 5,000 rows with 2 filters + 1 sort in < 300 ms p95 on a Raspberry Pi 5-class machine.
- The web grid is virtualized (TanStack Virtual) and fetches pages of 200 rows (50 per group).

## 9. Embedded views

- Permissions come from the collection, never from the page holding the embed. Editors of the collection can edit cells, add rows and drag cards. Changing properties or saving the view is done in the full collection.
- Shows up to 50 rows and a link to the full collection.
- View gone: the collection's first view, with a note. Collection gone, trashed or not readable: "This collection isn't available", the same text in every case and without its name.

## 10. Published collections

A published collection shows its title, body and a plain list of its rows (the first 1,000) as links: no columns or values. The Publish dialog says so. Embedded views in published pages show "Embedded content is not available.".
