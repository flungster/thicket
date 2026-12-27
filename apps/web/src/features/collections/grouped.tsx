import { flexRender } from '@tanstack/react-table'
import { getCoreRowModel, useLegacyTable, type LegacyColumnDef } from '@tanstack/react-table/legacy'
import { useMemo } from 'react'
import type { components } from '../../api/schema'
import { useToast } from '../../components/ui/toast'
import { flattenRows, linkTitles, useCreateRow, useGroupRows } from './api'
import type { SchemaProperty, ViewDefinition } from './api'
import { TITLE_WIDTH } from './cells'
import type { FilterNode } from './filter-menu'
import { ParkedRow, useRowParking } from './parking'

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
  filterDoc,
  formKey,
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
  /** The effective filter; parked rows are shown only when it is set (COL§3.3). */
  filterDoc: FilterNode | null
  /** The serialized form (filter, sort and groupBy) the rows were queried with. */
  formKey: string | undefined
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
  // COL§3.3: a row edited out of this group, or created here and excluded by
  // the filter, stays parked in its section with a note. The group key joins
  // viewId: regrouping must not carry over rows parked under the old grouping.
  const parking = useRowParking({
    pageId,
    rows,
    filterDoc: filterDoc ?? null,
    viewKey: `${viewId}:${groupKey}`,
    formKey,
    loading: rowsQuery.isLoading, // R6-F41: an empty loading state is not "rows vanished".
  })
  // The parked refresh carries page links this group's query no longer returns.
  const titles = useMemo(() => {
    const merged = linkTitles(rowsQuery.data?.pages)
    for (const [id, name] of parking.extraTitles) if (!merged.has(id)) merged.set(id, name)
    return merged
  }, [rowsQuery.data, parking.extraTitles])
  const columns = makeColumns(titles)
  const table = useLegacyTable({ data: rows, columns, getCoreRowModel: getCoreRowModel() })
  const [headerGroup] = table.getHeaderGroups()
  const slug = group.value ?? 'none'
  const createRow = useCreateRow(pageId)
  const { toast } = useToast()

  return (
    <section className="rounded-control border border-border" data-testid={`group-section-${slug}`}>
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
                {
                  onError: () => toast('Could not add row'),
                  // COL§3.3: remember the live copy so it can be parked in this
                  // section when the filter excludes the new row.
                  onSuccess: (row) => parking.trackCreated(row as CollectionRow),
                },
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
          {rows.length === 0 && !rowsQuery.isFetching && parking.parkedRows.length === 0 ? (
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
              {parking.parkedRows.map((row) => (
                <ParkedRow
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
