import { flexRender } from '@tanstack/react-table'
import { getCoreRowModel, useLegacyTable, type LegacyColumnDef } from '@tanstack/react-table/legacy'
import type { components } from '../../api/schema'
import { flattenRows, linkTitles, useGroupRows, type SchemaProperty } from './api'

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
  pageId,
  viewId,
  definition,
  makeColumns,
  widthOf,
}: {
  group: CollectionGroup
  property?: SchemaProperty
  pageId: string
  viewId: string
  definition: Record<string, unknown> | undefined
  makeColumns: (titles: Map<string, string>) => LegacyColumnDef<CollectionRow>[]
  widthOf: (key: string) => number
}) {
  // The CHECKBOX groups arrive as the strings "true"/"false" (COL§3.1); the
  // query's group selection wants a boolean for CHECKBOX properties.
  const value = property?.type === 'CHECKBOX' ? group.value === 'true' : group.value
  const rowsQuery = useGroupRows(pageId, viewId, definition, { value })
  const rows = flattenRows(rowsQuery.data?.pages)
  const titles = linkTitles(rowsQuery.data?.pages)
  const columns = makeColumns(titles)
  const table = useLegacyTable({ data: rows, columns, getCoreRowModel: getCoreRowModel() })
  const [headerGroup] = table.getHeaderGroups()
  const slug = group.value ?? 'none'

  return (
    <section className="rounded-control border border-border" data-testid={`group-section-${slug}`}>
      <h3 className="flex items-center gap-2 border-b border-border bg-bg-subtle px-2 py-1 text-sm font-semibold text-text">
        {groupLabel(group, property)}
        <span className="text-xs font-normal text-text-muted" data-testid={`group-total-${slug}`}>
          {group.total} {group.total === 1 ? 'row' : 'rows'}
        </span>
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
                    ? { width: 280, minWidth: 280 }
                    : { width: widthOf(header.id) }
                }
              >
                {flexRender(header.column.columnDef.header, header.getContext())}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.length === 0 && !rowsQuery.isFetching ? (
            <tr>
              <td colSpan={columns.length} className="px-2 py-2 text-sm text-text-muted">
                No rows
              </td>
            </tr>
          ) : (
            table.getRowModel().rows.map((row) => (
              <tr key={row.id} data-row-id={row.original.id} className="border-b border-border">
                {row.getVisibleCells().map((cell) => (
                  <td
                    key={cell.id}
                    className="max-w-0 truncate p-0"
                    style={
                      cell.column.id === 'title'
                        ? { width: 280, minWidth: 280 }
                        : { width: widthOf(cell.column.id) }
                    }
                  >
                    {flexRender(cell.column.columnDef.cell, cell.getContext())}
                  </td>
                ))}
              </tr>
            ))
          )}
        </tbody>
      </table>
      <div className="flex items-center justify-between px-2 py-1 text-xs text-text-muted">
        <span>{rowsQuery.isFetching ? 'Loading…' : `${rows.length} of ${group.total} loaded`}</span>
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
  )
}
