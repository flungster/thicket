import { flexRender } from '@tanstack/react-table'
import { getCoreRowModel, useLegacyTable, type LegacyColumnDef } from '@tanstack/react-table/legacy'
import { useCallback, useMemo } from 'react'
import type { components } from '../../api/schema'
import { useToast } from '../../components/ui/toast'
import { SkeletonBlock } from '../../components/ui/skeleton'
import { flattenRows, linkTitles, useCreateRow, useGroupRows } from './api'
import type { SchemaProperty, ViewDefinition } from './api'
import { TITLE_WIDTH } from './cells'
import { UnlistedRow, unlisted, withTitles, type ChangedRow } from './parking'
import { RowTracking } from './row-tracking'

type CollectionRow = components['schemas']['CollectionRow']
type CollectionGroup = components['schemas']['CollectionGroup']

/**
 * The label of one group (COL§3.1): the value itself, "No value" for the
 * missing group, and Checked/Unchecked for the CHECKBOX group.
 */
export function groupLabel(group: CollectionGroup, property?: SchemaProperty) {
  if (group.value === null) return 'No value'
  if (property?.type === 'CHECKBOX') return group.value === 'true' ? 'Checked' : 'Unchecked'
  return group.value
}

/**
 * GroupSection is one group of a grouped view (M5-T06c, COL§3.1): its own
 * rows query 50 at a time with its own loading state, the group's true total
 * in the header, and the same columns as the ungrouped grid. Each section
 * loads independently, so a slow group never blocks the others.
 */
export function GroupSection({
  group,
  property,
  groupKey,
  pageId,
  canEdit,
  prefill,
  viewId,
  definition,
  parked,
  parkedTitles,
  track,
  properties,
  spaceId,
  makeColumns,
  widthOf,
}: {
  group: CollectionGroup
  property?: SchemaProperty
  groupKey: string
  pageId: string
  canEdit: boolean
  /** COL§3.3: the filter's clear values; the group's own value wins. */
  prefill: { title?: string; properties: Record<string, unknown> }
  viewId: string
  definition: ViewDefinition | undefined
  /** The rows changed in this section that the filter excludes (COL§3.3). */
  parked: ChangedRow[]
  parkedTitles: Map<string, string>
  /** Reports a row created or edited here, with the group it was in. */
  track: (rowId: string, origin: string | null) => void
  properties: SchemaProperty[]
  spaceId: string
  makeColumns: (titles: Map<string, string>) => LegacyColumnDef<CollectionRow>[]
  widthOf: (key: string) => number
}) {
  // The CHECKBOX groups arrive as the strings "true"/"false" (COL§3.1); the
  // query's group selection wants a boolean for CHECKBOX properties.
  const value = property?.type === 'CHECKBOX' ? group.value === 'true' : group.value
  const rowsQuery = useGroupRows(pageId, viewId, definition, { value })
  const rows = flattenRows(rowsQuery.data?.pages)
  const trackRow = useCallback((rowId: string) => track(rowId, group.value), [track, group.value])
  const parkedRows = unlisted(parked, rows)
  const titles = useMemo(
    () => withTitles(linkTitles(rowsQuery.data?.pages), parkedTitles),
    [rowsQuery.data, parkedTitles],
  )
  const columns = makeColumns(titles)
  const table = useLegacyTable({ data: rows, columns, getCoreRowModel: getCoreRowModel() })
  const [headerGroup] = table.getHeaderGroups()
  const slug = group.value ?? 'none'
  const createRow = useCreateRow(pageId, trackRow)
  const { toast } = useToast()

  return (
    <RowTracking.Provider value={trackRow}>
      <section
        className="rounded-control border border-border"
        data-testid={`group-section-${slug}`}
      >
        <h3 className="flex items-center gap-2 border-b border-border bg-bg-subtle px-2 py-1 text-sm font-semibold text-text">
          {groupLabel(group, property)}
          <span className="text-xs font-normal text-text-muted" data-testid={`group-total-${slug}`}>
            {group.total} {group.total === 1 ? 'row' : 'rows'}
          </span>
          {canEdit && (
            <button
              type="button"
              className="ml-auto rounded-control border border-border px-2 py-0.5 text-xs font-normal text-text-muted hover:text-text"
              data-testid={`group-new-row-${slug}`}
              // COL§3.3: a row added in a group takes the group's value on top
              // of the filter's prefill. The "No value" group sets nothing.
              onClick={() =>
                createRow.mutate(
                  {
                    title: prefill.title ?? 'Untitled',
                    properties:
                      value === null
                        ? Object.keys(prefill.properties).length > 0
                          ? prefill.properties
                          : undefined
                        : { ...prefill.properties, [groupKey]: value },
                  },
                  { onError: () => toast('Could not add row') },
                )
              }
            >
              + Row
            </button>
          )}
        </h3>
        <table className="w-full border-collapse text-left">
          <thead>
            <tr>
              {headerGroup.headers.map((header) => (
                <th
                  key={header.id}
                  className="border-b border-border px-2 py-1 text-xs font-semibold text-text-muted"
                  style={
                    header.id === 'title'
                      ? { width: TITLE_WIDTH, minWidth: TITLE_WIDTH }
                      : { width: widthOf(header.id) }
                  }
                >
                  {flexRender(header.column.columnDef.header, header.getContext())}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.length === 0 && !rowsQuery.isFetching && parkedRows.length === 0 ? (
              <tr>
                <td colSpan={columns.length} className="px-2 py-2 text-sm text-text-muted">
                  No rows
                </td>
              </tr>
            ) : (
              <>
                {table.getRowModel().rows.map((row) => (
                  <tr key={row.id} data-row-id={row.original.id} className="border-b border-border">
                    {row.getVisibleCells().map((cell) => (
                      <td
                        key={cell.id}
                        className="max-w-0 truncate p-0"
                        style={
                          cell.column.id === 'title'
                            ? { width: TITLE_WIDTH, minWidth: TITLE_WIDTH }
                            : { width: widthOf(cell.column.id) }
                        }
                      >
                        {typeof cell.column.columnDef.cell === 'function'
                          ? cell.column.columnDef.cell(cell.getContext())
                          : cell.column.columnDef.cell}
                      </td>
                    ))}
                  </tr>
                ))}
                {/* COL§3.3: rows that stopped matching stay in this section with the note. */}
                {parkedRows.map(({ row }) => (
                  <UnlistedRow
                    matches={false}
                    key={row.id}
                    row={row}
                    properties={properties}
                    titles={titles}
                    pageId={pageId}
                    spaceId={spaceId}
                    canEdit={canEdit}
                    widthOf={widthOf}
                  />
                ))}
              </>
            )}
          </tbody>
        </table>
        <div className="flex items-center justify-between px-2 py-1 text-xs text-text-muted">
          <span role="status">
            {rowsQuery.isFetching ? (
              <>
                <span className="sr-only">Loading</span>
                <SkeletonBlock className="inline-block h-3 w-24 align-middle" />
              </>
            ) : (
              `${rows.length} of ${group.total} loaded`
            )}
          </span>
          {rowsQuery.hasNextPage && (
            <button
              type="button"
              className="rounded-control border border-border px-2 py-0.5 text-xs text-text-muted hover:text-text"
              data-testid={`group-load-more-${slug}`}
              disabled={rowsQuery.isFetchingNextPage}
              onClick={() => void rowsQuery.fetchNextPage()}
            >
              Load more
            </button>
          )}
        </div>
      </section>
    </RowTracking.Provider>
  )
}
