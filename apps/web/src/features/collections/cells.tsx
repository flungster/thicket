import { Link } from 'react-router'
import type { components } from '../../api/schema'
import { cn } from '../../lib/cn'
import type { SchemaProperty } from './api'

type CollectionRow = components['schemas']['CollectionRow']

/** `[[Title|uuid]]` as stored for PAGE_LINK values (COL§2.1). */
const PAGE_LINK_RE = /\[\[[^[\]|]*\|([0-9a-fA-F-]{36})\]\]/

/**
 * PropertyValue renders one cell read-only (M5-T05b-1): every type shows
 * its stored value, values the schema rejects get the red invalid outline
 * (COL§2.1) and nothing is coerced. The interactive editors for TEXT,
 * NUMBER, CHECKBOX and URL arrive with M5-T05b-2, the option popovers and
 * pickers with M5-T05c.
 */
export function PropertyValue({
  property,
  row,
  titles,
}: {
  property: SchemaProperty
  row: CollectionRow
  titles: Map<string, string>
}) {
  const value = row.properties[property.key]
  const invalid = row.invalid.includes(property.key)

  return (
    <div
      data-testid={`cell-${property.key}`}
      data-invalid={invalid || undefined}
      className={cn(
        'truncate px-2 py-1 text-sm text-text',
        invalid && 'outline outline-1 -outline-offset-1 outline-danger',
      )}
      title={typeof value === 'string' ? value : undefined}
    >
      {renderValue(property, value, titles)}
    </div>
  )
}

/** renderValue picks the display for one stored value by property type. */
function renderValue(property: SchemaProperty, value: unknown, titles: Map<string, string>) {
  if (value === null || value === undefined || value === '') return null

  switch (property.type) {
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
      const title = match ? titles.get(match[1]) : undefined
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
