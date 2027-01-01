import { Pencil, Square, SquareCheck } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import type { components } from '../../api/schema'
import { cn } from '../../lib/cn'
import { PageIcon } from '../../components/page-icon'
import { IconTip } from '../../components/ui/tooltip'
import { useSetProperty, useUnsetProperty, type SchemaProperty } from './api'
import { DateCell } from './date-cell'
import { PageLinkCell, PersonCell } from './link-cells'
import { OptionCell } from './option-cell'
import { InvalidMark } from './invalid-mark'

type CollectionRow = components['schemas']['CollectionRow']

const invalidShell = 'outline outline-1 -outline-offset-1 outline-danger'
const cellShell = 'truncate px-2 py-1 text-sm text-text'

/** Fixed width of the Title column in grid and grouped views. */
export const TITLE_WIDTH = 280

/**
 * PropertyValue renders one cell (M5-T05b): TEXT, NUMBER, CHECKBOX and URL
 * edit in place and save through PATCH properties under the row version;
 * the other types stay read-only until M5-T05c. Values the schema rejects
 * get the red invalid outline and a warning icon (color is never the only
 * signal) and nothing is coerced (COL§2.1).
 */
export function PropertyValue({
  property,
  row,
  titles,
  pageId,
  spaceId,
  canEdit = true,
  canManageOptions = true,
}: {
  property: SchemaProperty
  row: CollectionRow
  titles: Map<string, string>
  pageId: string
  spaceId: string
  /** Without it the cell only displays (COL§3.2). */
  canEdit?: boolean
  /** Without it option cells pick values but cannot create, rename or delete options (COL§9). */
  canManageOptions?: boolean
}) {
  const value = row.properties[property.key]
  const invalid = row.invalid.includes(property.key)

  if (property.type === 'TEXT' || property.type === 'NUMBER' || property.type === 'URL') {
    return (
      <TextLikeCell
        property={property}
        row={row}
        value={value}
        invalid={invalid}
        pageId={pageId}
        canEdit={canEdit}
      />
    )
  }
  if (property.type === 'CHECKBOX') {
    return (
      <CheckboxCell
        property={property}
        row={row}
        value={value}
        invalid={invalid}
        pageId={pageId}
        canEdit={canEdit}
      />
    )
  }
  if (
    property.type === 'SELECT' ||
    property.type === 'MULTI_SELECT' ||
    property.type === 'STATUS'
  ) {
    return (
      <OptionCell
        property={property}
        row={row}
        pageId={pageId}
        canEdit={canEdit}
        canManageOptions={canManageOptions}
      />
    )
  }
  if (property.type === 'DATE') {
    return <DateCell property={property} row={row} pageId={pageId} canEdit={canEdit} />
  }
  if (property.type === 'PERSON') {
    return (
      <PersonCell
        property={property}
        row={row}
        pageId={pageId}
        spaceId={spaceId}
        canEdit={canEdit}
      />
    )
  }
  if (property.type === 'PAGE_LINK') {
    return (
      <PageLinkCell
        property={property}
        row={row}
        titles={titles}
        pageId={pageId}
        canEdit={canEdit}
      />
    )
  }
}

/** TextLikeCell edits string-valued cells: click to edit, Enter or blur saves. */
function TextLikeCell({
  property,
  row,
  value,
  invalid,
  pageId,
  canEdit = true,
}: {
  property: SchemaProperty
  row: CollectionRow
  value: unknown
  invalid: boolean
  pageId: string
  canEdit?: boolean
}) {
  const setProperty = useSetProperty(pageId, row.id)
  const unsetProperty = useUnsetProperty(pageId, row.id)
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)
  // The display button: Enter or Space starts editing, and after Enter or Escape focus returns here.
  const displayRef = useRef<HTMLButtonElement | null>(null)
  const restoreFocus = useRef(false)

  useEffect(() => {
    if (editing) inputRef.current?.select()
  }, [editing])

  useEffect(() => {
    if (!editing && restoreFocus.current) {
      displayRef.current?.focus()
      restoreFocus.current = false
    }
  }, [editing])

  const beginEdit = () => {
    setDraft(typeof value === 'string' ? value : value == null ? '' : String(value))
    restoreFocus.current = false // only Enter/Escape restores focus; a click elsewhere does not.
    setEditing(true)
  }

  const commit = () => {
    setEditing(false)
    const current = typeof value === 'string' ? value : value == null ? '' : String(value)
    if (draft === current) return
    if (draft.trim() === '') {
      // Clearing a cell unsets the key rather than storing an empty string.
      void unsetProperty.mutate({ version: row.version, key: property.key })
      return
    }
    // NUMBER keeps non-numeric drafts as stored strings: the server flags
    // them invalid and nothing is coerced (COL§2.1). Non-finite values stay
    // strings too — JSON would turn Infinity into null on the wire.
    const next: unknown =
      property.type === 'NUMBER' && draft.trim() !== '' && Number.isFinite(Number(draft))
        ? Number(draft)
        : draft
    void setProperty.mutate({ version: row.version, key: property.key, value: next })
  }

  const isUrlValue = property.type === 'URL' && typeof value === 'string' && value !== ''

  if (!canEdit) {
    // Viewers see the value (URLs keep their link) but no edit control.
    return (
      <div
        data-testid={`cell-${property.key}`}
        data-invalid={invalid || undefined}
        className={cn(cellShell, invalid && invalidShell)}
        title={typeof value === 'string' ? value : undefined}
      >
        {invalid && <InvalidMark />}
        {renderDisplay(property.type, value)}
      </div>
    )
  }

  return (
    <>
      {editing ? (
        <input
          ref={inputRef}
          className="w-full rounded-sm border border-accent bg-bg px-1 text-sm outline-none focus-visible:ring-2 focus-visible:ring-accent"
          type={property.type === 'URL' ? 'url' : 'text'}
          inputMode={property.type === 'NUMBER' ? 'decimal' : undefined}
          value={draft}
          onChange={(event) => setDraft(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              event.preventDefault()
              restoreFocus.current = true
              commit()
            }
            if (event.key === 'Escape') {
              event.preventDefault()
              restoreFocus.current = true
              setEditing(false)
            }
          }}
          onBlur={commit}
          onClick={(event) => event.stopPropagation()}
          data-testid={`cell-editor-${property.key}`}
        />
      ) : isUrlValue ? (
        // A URL shows as a link; the edit button stays a separate element, never nested.
        <div
          data-testid={`cell-${property.key}`}
          data-invalid={invalid || undefined}
          className={cn(cellShell, 'flex items-center gap-1', invalid && invalidShell)}
          title={typeof value === 'string' ? value : undefined}
        >
          {invalid && <InvalidMark className="shrink-0" />}
          <a
            href={value as string}
            target="_blank"
            rel="noreferrer"
            className="min-w-0 flex-1 truncate text-accent hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
          >
            {value}
          </a>
          <IconTip label={`Edit ${property.name}`}>
            <button
              ref={displayRef}
              type="button"
              aria-label={`Edit ${property.name}`}
              onClick={beginEdit}
              className="shrink-0 rounded-sm px-1 text-text-muted outline-none hover:text-text focus-visible:ring-accent focus-visible:ring-2"
            >
              <Pencil className="h-3.5 w-3.5" aria-hidden />
            </button>
          </IconTip>
        </div>
      ) : (
        <button
          ref={displayRef}
          type="button"
          data-testid={`cell-${property.key}`}
          data-invalid={invalid || undefined}
          onClick={beginEdit} // Enter or Space starts editing, like a click.
          className={cn(
            cellShell,
            'w-full cursor-text text-left outline-none focus-visible:ring-accent focus-visible:ring-2',
            invalid && invalidShell,
          )}
          title={typeof value === 'string' ? value : undefined}
        >
          {invalid && <InvalidMark />}
          {renderDisplay(property.type, value)}
        </button>
      )}
    </>
  )
}

/** CheckboxCell toggles on click; missing means false (COL§2.1). */
function CheckboxCell({
  property,
  row,
  value,
  invalid,
  pageId,
  canEdit = true,
}: {
  property: SchemaProperty
  row: CollectionRow
  value: unknown
  invalid: boolean
  pageId: string
  canEdit?: boolean
}) {
  const setProperty = useSetProperty(pageId, row.id) // same per-row scope as text cells.
  const checked = value === true

  if (!canEdit) {
    // Viewers see the box but cannot toggle it: no button, no role.
    return (
      <div
        data-testid={`cell-${property.key}`}
        data-invalid={invalid || undefined}
        className={cn(cellShell, invalid && invalidShell)}
      >
        {invalid && <InvalidMark />}
        {value == null || typeof value === 'boolean' ? (
          // Missing means false (COL§2.1): show the empty box, not nothing.
          <span aria-label={checked ? 'checked' : 'unchecked'}>
            {checked ? (
              <SquareCheck className="h-4 w-4" aria-hidden />
            ) : (
              <Square className="h-4 w-4" aria-hidden />
            )}
          </span>
        ) : (
          <span>{String(value)}</span>
        )}
      </div>
    )
  }

  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={checked}
      data-testid={`cell-${property.key}`}
      data-invalid={invalid || undefined}
      className={cn(
        cellShell,
        'w-full cursor-pointer text-left outline-none focus-visible:ring-accent focus-visible:ring-2',
        invalid && invalidShell,
      )}
      onClick={() =>
        void setProperty.mutate({
          version: row.version,
          key: property.key,
          value: !checked,
        })
      }
    >
      {invalid && <InvalidMark />}
      {value == null || typeof value === 'boolean' ? (
        // Missing means false (COL§2.1): show the empty box, not nothing.
        <span aria-label={checked ? 'checked' : 'unchecked'}>
          {checked ? (
            <SquareCheck className="h-4 w-4" aria-hidden />
          ) : (
            <Square className="h-4 w-4" aria-hidden />
          )}
        </span>
      ) : (
        <span>{String(value)}</span>
      )}
    </button>
  )
}

/** renderDisplay picks the display for one stored value by property type. */
function renderDisplay(type: string, value: unknown) {
  if (value === null || value === undefined || value === '') return null

  switch (type) {
    case 'CHECKBOX':
      // Missing means false (COL§2.1); only a real boolean ticks the box.
      if (typeof value !== 'boolean') return String(value)
      return (
        <span aria-label={value ? 'checked' : 'unchecked'}>
          {value ? (
            <SquareCheck className="h-4 w-4" aria-hidden />
          ) : (
            <Square className="h-4 w-4" aria-hidden />
          )}
        </span>
      )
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
    default: // TEXT and NUMBER display their stored form; lists join with commas.
      if (Array.isArray(value)) return value.join(', ')
      return String(value)
  }
}

/** TitleCell is the grid's fixed first column: the row page, openable full-page. */
export function TitleCell({ row }: { row: CollectionRow }) {
  return (
    <Link
      to={`/p/${row.id}`}
      className="flex items-center gap-1 truncate px-2 py-1 text-sm text-text hover:underline"
      data-testid={`row-title-${row.title}`}
    >
      <PageIcon icon={row.icon} />
      <span className="truncate">{row.title || 'Untitled'}</span>
    </Link>
  )
}
