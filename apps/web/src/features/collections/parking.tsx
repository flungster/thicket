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
import { PropertyValue, TITLE_WIDTH, TitleCell } from './cells'

type CollectionRow = components['schemas']['CollectionRow']

/** Where a row was when this client changed it: a group's value, or undefined outside groups. */
type Origin = string | null | undefined

/** A row the filter excludes, and the group it was changed in. */
export interface Parked {
  row: CollectionRow
  origin: Origin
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

  const parked = useMemo<Parked[]>(() => {
    const matching = new Set(data?.matching)
    return (data?.items ?? [])
      .filter((row) => tracked.rows.has(row.id) && !matching.has(row.id))
      .map((row) => ({ row, origin: tracked.rows.get(row.id) }))
  }, [data, tracked.rows])
  const titles = useMemo(() => linkTitles(data ? [data] : undefined), [data])

  return { parked, titles, track }
}

/** withTitles adds the parked rows' page-link titles to a query's own. */
export function withTitles(own: Map<string, string>, parked: Map<string, string>) {
  return new Map([...parked, ...own])
}

/** One parked row (COL§3.3): every cell stays editable, with the note under
 *  the title in the first column. */
export function ParkedRow({
  row,
  properties,
  titles,
  pageId,
  spaceId,
  canEdit,
  widthOf,
  canManageOptions = true,
}: {
  row: CollectionRow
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
    <tr data-row-id={row.id} data-parked="true" className="border-b border-border opacity-70">
      <td className="max-w-0 truncate p-0" style={{ width: 280, minWidth: 280 }}>
        <TitleCell row={row} />
        {/* The note lives in the first cell, under the title (COL§3.3). */}
        <p className="px-2 pb-1 text-xs text-text-muted" data-testid="row-filter-note">
          This row doesn't match the current filter
        </p>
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
}: { parked: Parked[] } & Omit<Parameters<typeof ParkedRow>[0], 'row'>) {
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
            <ParkedRow key={row.id} row={row} {...cells} />
          ))}
        </tbody>
      </table>
    </div>
  )
}
