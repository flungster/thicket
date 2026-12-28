import { hashKey } from '@tanstack/react-query'
import { useCallback, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { components } from '../../api/schema'
import {
  linkTitles,
  useRowsSettled,
  useTrackedRows,
  type SchemaProperty,
  type ViewDefinition,
} from './api'
import { cn } from '../../lib/cn'
import { PropertyValue, TITLE_WIDTH, TitleCell } from './cells'

type CollectionRow = components['schemas']['CollectionRow']

/** Where a row was when this client changed it: a group's value, or undefined outside groups. */
type Origin = string | null | undefined

/** A row created or edited here. One that does not match the filter is parked. */
export interface ChangedRow {
  row: CollectionRow
  /** The group it was changed in. */
  origin: Origin
  matches: boolean
}

/**
 * useRowParking implements COL§3.3 for one shown view, grouped or not: a row
 * created or edited here that the filter excludes stays visible until a reload
 * or a view change. It tracks only the rows this client changed, and asks the
 * server which of them match: a row missing from the loaded results may just as
 * well sort further down, or have been changed by someone else.
 */
export function useRowParking({
  pageId,
  viewId,
  saved,
  override,
}: {
  pageId: string
  viewId: string
  saved: ViewDefinition
  /** The unsaved draft; it replaces the saved definition whole. */
  override?: ViewDefinition
}) {
  const { filter, sort, groupBy } = override ?? saved
  // hashKey ignores key order: the server returns a saved filter reordered.
  const formKey = hashKey([viewId, filter ?? null, sort ?? null, groupBy ?? null])

  const [tracked, setTracked] = useState({ formKey, rows: new Map<string, Origin>() })
  if (tracked.formKey !== formKey) setTracked({ formKey, rows: new Map() })
  // The refetch after an edit runs before the next render: it reads the ids here.
  const latest = useRef(tracked.rows)
  useLayoutEffect(() => {
    latest.current = tracked.rows
  }, [tracked.rows])

  const track = useCallback((rowId: string, origin?: Origin) => {
    const rows = new Map(latest.current).set(rowId, origin)
    latest.current = rows
    setTracked((prev) => ({ ...prev, rows }))
  }, [])

  const settled = useRowsSettled(pageId)
  const { data } = useTrackedRows({
    pageId,
    viewId,
    definition: override,
    filtered: Boolean(filter),
    formKey,
    rowIds: () => [...latest.current.keys()],
    // An answer from before a pending write would show the row without it.
    enabled: settled && tracked.rows.size > 0,
  })

  const changed = useMemo(() => {
    const matching = new Set(data?.matching)
    return (data?.items ?? [])
      .filter((row) => tracked.rows.has(row.id))
      .map((row) => ({ row, origin: tracked.rows.get(row.id), matches: matching.has(row.id) }))
  }, [data, tracked.rows])
  const titles = useMemo(() => linkTitles(data ? [data] : undefined), [data])

  return { changed, titles, track }
}

/**
 * unlisted picks the changed rows missing from the shown ones: parked rows, and
 * matching rows that sort past the loaded or shown results. A row moves between
 * the two lists as two queries settle, so it may briefly be in both.
 */
export function unlisted(changed: ChangedRow[], shown: CollectionRow[]) {
  const ids = new Set(shown.map((row) => row.id))
  return changed.filter(({ row }) => !ids.has(row.id))
}

/** withTitles adds the parked rows' page-link titles to a query's own. */
export function withTitles(own: Map<string, string>, parked: Map<string, string>) {
  return new Map([...parked, ...own])
}

/**
 * One changed row outside the results: every cell stays editable. A row the
 * filter excludes has the note under its title (COL§3.3).
 */
export function UnlistedRow({
  row,
  matches,
  properties,
  titles,
  pageId,
  spaceId,
  canEdit,
  widthOf,
  canManageOptions = true,
}: {
  row: CollectionRow
  matches: boolean
  properties: SchemaProperty[]
  titles: Map<string, string>
  pageId: string | undefined
  spaceId: string
  canEdit: boolean
  widthOf: (key: string) => number
  /** Without it option cells pick values but cannot manage options (COL§9). */
  canManageOptions?: boolean
}) {
  return (
    <tr
      data-row-id={row.id}
      data-parked={!matches || undefined}
      className={cn('border-b border-border', !matches && 'opacity-70')}
    >
      <td className="max-w-0 truncate p-0" style={{ width: TITLE_WIDTH, minWidth: TITLE_WIDTH }}>
        <TitleCell row={row} />
        {!matches && (
          <p className="px-2 pb-1 text-xs text-text-muted" data-testid="row-filter-note">
            This row doesn't match the current filter
          </p>
        )}
      </td>
      {properties.map((property) => (
        <td
          key={property.key}
          className="max-w-0 truncate p-0"
          style={{ width: widthOf(property.key) }}
        >
          <PropertyValue
            property={property}
            row={row}
            titles={titles}
            pageId={pageId ?? ''}
            spaceId={spaceId}
            canEdit={canEdit}
            canManageOptions={canManageOptions} // COL§9: embeds pass false.
          />
        </td>
      ))}
    </tr>
  )
}

/** The parked rows of a grouped view that no section shows. */
export function ParkedTable({
  parked,
  ...cells
}: { parked: ChangedRow[] } & Omit<Parameters<typeof UnlistedRow>[0], 'row' | 'matches'>) {
  const header = 'border-b border-border px-2 py-1 text-xs font-semibold text-text-muted'
  return (
    <div className="rounded-control border border-border" data-testid="parked-rows">
      <table className="w-full border-collapse text-left">
        <thead>
          <tr>
            <th className={header} style={{ width: TITLE_WIDTH, minWidth: TITLE_WIDTH }}>
              Title
            </th>
            {cells.properties.map((property) => (
              <th
                key={property.key}
                className={header}
                style={{ width: cells.widthOf(property.key) }}
              >
                {property.name}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {parked.map(({ row }) => (
            <UnlistedRow key={row.id} row={row} matches={false} {...cells} />
          ))}
        </tbody>
      </table>
    </div>
  )
}
