import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import type { components } from '../../api/schema'
import { cn } from '../../lib/cn'
import { useSetProperty, useUnsetProperty, type SchemaProperty } from './api'
import { DateCell } from './date-cell'
import { PageLinkCell, PersonCell } from './link-cells'
import { OptionCell } from './option-cell'

type CollectionRow = components['schemas']['CollectionRow']

/** `[[Title|uuid]]` as stored for PAGE_LINK values (COL§2.1). */
const PAGE_LINK_RE = /\[\[[^[\]|]*\|([0-9a-fA-F-]{36})\]\]/

const invalidShell = 'outline outline-1 -outline-offset-1 outline-danger'
const cellShell = 'truncate px-2 py-1 text-sm text-text'

/**
 * PropertyValue renders one cell (M5-T05b): TEXT, NUMBER, CHECKBOX and URL
 * edit in place and save through PATCH properties under the row version;
 * the other types stay read-only until M5-T05c. Values the schema rejects
 * get the red invalid outline and a ⚠ icon (color is never the only signal)
 * and nothing is coerced (COL§2.1).
 */
export function PropertyValue({
  property,
  row,
  titles,
  pageId,
  spaceId,
  viewId,
}: {
  property: SchemaProperty
  row: CollectionRow
  titles: Map<string, string>
  pageId: string
  spaceId: string
  viewId: string
}) {
  const value = row.properties[property.key]
  const invalid = row.invalid.includes(property.key)

  if (property.type === 'TEXT' || property.type === 'NUMBER' || property.type === 'URL') {
    return (
      <TextLikeCell property={property} row={row} value={value} invalid={invalid} pageId={pageId} />
    )
  }
  if (property.type === 'CHECKBOX') {
    return (
      <CheckboxCell property={property} row={row} value={value} invalid={invalid} pageId={pageId} />
    )
  }
  if (
    property.type === 'SELECT' ||
    property.type === 'MULTI_SELECT' ||
    property.type === 'STATUS'
  ) {
    return <OptionCell property={property} row={row} pageId={pageId} viewId={viewId} />
  }
  if (property.type === 'DATE') {
    return <DateCell property={property} row={row} pageId={pageId} />
  }
  if (property.type === 'PERSON') {
    return <PersonCell property={property} row={row} pageId={pageId} spaceId={spaceId} />
  }
  if (property.type === 'PAGE_LINK') {
    return <PageLinkCell property={property} row={row} titles={titles} pageId={pageId} />
  }
  return <ReadOnlyValue property={property} value={value} titles={titles} invalid={invalid} />
}

/** TextLikeCell edits string-valued cells: click to edit, Enter or blur saves. */
function TextLikeCell({
  property,
  row,
  value,
  invalid,
  pageId,
}: {
  property: SchemaProperty
  row: CollectionRow
  value: unknown
  invalid: boolean
  pageId: string
}) {
  const setProperty = useSetProperty(pageId, row.id) // scoped per row: quick edits serialize (R6-F24)...
  const unsetProperty = useUnsetProperty(pageId, row.id) // ... and share the tracked version.
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (editing) inputRef.current?.select()
  }, [editing])

  const commit = () => {
    setEditing(false)
    const current = typeof value === 'string' ? value : value == null ? '' : String(value)
    if (draft === current) return
    if (draft.trim() === '') {
      // Clearing a cell unsets the key rather than storing an empty string.
      void unsetProperty.mutate({ rowId: row.id, version: row.version, key: property.key })
      return
    }
    // NUMBER keeps non-numeric drafts as stored strings: the server flags
    // them invalid and nothing is coerced (COL§2.1).
    const next: unknown =
      property.type === 'NUMBER' && draft.trim() !== '' && !Number.isNaN(Number(draft))
        ? Number(draft)
        : draft
    void setProperty.mutate({ rowId: row.id, version: row.version, key: property.key, value: next })
  }

  return (
    <div
      data-testid={`cell-${property.key}`}
      data-invalid={invalid || undefined}
      className={cn(cellShell, 'cursor-text', invalid && invalidShell)}
      title={typeof value === 'string' ? value : undefined}
      onClick={() => {
        setDraft(typeof value === 'string' ? value : value == null ? '' : String(value))
        setEditing(true)
      }}
    >
      {editing ? (
        <input
          ref={inputRef}
          className="w-full rounded-sm border border-accent bg-bg px-1 text-sm outline-none"
          type={property.type === 'URL' ? 'url' : 'text'}
          inputMode={property.type === 'NUMBER' ? 'decimal' : undefined}
          value={draft}
          onChange={(event) => setDraft(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') commit()
            if (event.key === 'Escape') setEditing(false)
          }}
          onBlur={commit}
          onClick={(event) => event.stopPropagation()}
          data-testid={`cell-editor-${property.key}`}
        />
      ) : (
        <>
          {invalid && (
            <span aria-label="invalid value" className="mr-1">
              ⚠
            </span>
          )}
          {renderDisplay(property.type, value)}
        </>
      )}
    </div>
  )
}

/** CheckboxCell toggles on click; missing means false (COL§2.1). */
function CheckboxCell({
  property,
  row,
  value,
  invalid,
  pageId,
}: {
  property: SchemaProperty
  row: CollectionRow
  value: unknown
  invalid: boolean
  pageId: string
}) {
  const setProperty = useSetProperty(pageId, row.id) // same per-row scope as text cells (R6-F24).
  const checked = value === true
  return (
    <div
      data-testid={`cell-${property.key}`}
      data-invalid={invalid || undefined}
      className={cn(cellShell, 'cursor-pointer', invalid && invalidShell)}
      onClick={() =>
        void setProperty.mutate({
          rowId: row.id,
          version: row.version,
          key: property.key,
          value: !checked,
        })
      }
    >
      {invalid && (
        <span aria-label="invalid value" className="mr-1">
          ⚠
        </span>
      )}
      {typeof value === 'boolean' ? (
        <span aria-label={checked ? 'checked' : 'unchecked'}>{checked ? '☑' : '☐'}</span>
      ) : (
        <span>{value == null ? '☐' : String(value)}</span>
      )}
    </div>
  )
}

/** ReadOnlyValue displays the types without an editor yet (M5-T05c). */
function ReadOnlyValue({
  property,
  value,
  titles,
  invalid,
}: {
  property: SchemaProperty
  value: unknown
  titles: Map<string, string>
  invalid: boolean
}) {
  return (
    <div
      data-testid={`cell-${property.key}`}
      data-invalid={invalid || undefined}
      className={cn(cellShell, invalid && invalidShell)}
      title={typeof value === 'string' ? value : undefined}
    >
      {invalid && (
        <span aria-label="invalid value" className="mr-1">
          ⚠
        </span>
      )}
      {renderDisplay(property.type, value, titles)}
    </div>
  )
}

/** renderDisplay picks the display for one stored value by property type. */
function renderDisplay(type: string, value: unknown, titles?: Map<string, string>) {
  if (value === null || value === undefined || value === '') return null

  switch (type) {
    case 'CHECKBOX':
      // Missing means false (COL§2.1); only a real boolean ticks the box.
      if (typeof value !== 'boolean') return String(value)
      return <span aria-label={value ? 'checked' : 'unchecked'}>{value ? '☑' : '☐'}</span>
    case 'URL':
      if (typeof value !== 'string') return String(value)
      return (
        <a
          href={value}
          target="_blank"
          rel="noreferrer"
          className="text-accent hover:underline"
          onClick={(event) => event.stopPropagation()}
        >
          {value}
        </a>
      )
    case 'MULTI_SELECT':
      // A single string counts as a one-element list.
      if (Array.isArray(value)) return value.join(', ')
      return String(value)
    case 'PAGE_LINK': {
      const match = typeof value === 'string' ? PAGE_LINK_RE.exec(value) : null
      const title = match ? titles?.get(match[1]) : undefined
      // The target's current title, or "No access" when it is gone or unreadable.
      return <span>{title ?? (match ? 'No access' : String(value))}</span>
    }
    default:
      if (Array.isArray(value)) return value.join(', ')
      return String(value)
  }
}

/** TitleCell is the grid's fixed first column: the row page, openable full-page. */
export function TitleCell({ row }: { row: CollectionRow }) {
  return (
    <Link
      to={`/p/${row.id}`}
      className="block truncate px-2 py-1 text-sm text-text hover:underline"
      data-testid={`row-title-${row.title}`}
    >
      {row.icon ? `${row.icon} ` : ''}
      {row.title || 'Untitled'}
    </Link>
  )
}
