import { useEffect, useMemo, useRef, useState } from 'react'
import { flexRender } from '@tanstack/react-table'
import { getCoreRowModel, useLegacyTable, type LegacyColumnDef } from '@tanstack/react-table/legacy'
import { useVirtualizer } from '@tanstack/react-virtual'
import type { components } from '../../api/schema'
import { useToast } from '../../components/ui/toast'
import { AddColumnDialog } from './add-column'
import { flattenRows, linkTitles, useCollectionSchema, useCreateRow, useViewRows } from './api'
import { PropertyValue, TitleCell } from './cells'

type CollectionRow = components['schemas']['CollectionRow']

const ROW_HEIGHT = 33
const TITLE_WIDTH = 280
const COLUMN_WIDTH = 160
// Fetch the next 200-row page once this many rows stay visible (COL§8).
const FETCH_AHEAD = 20

/**
 * CollectionGrid is the table view (M5-T05b): the column and row model come
 * from TanStack Table, the row window from TanStack Virtual (COL§8), and
 * pages of 200 rows append while scrolling. A fixed Title column precedes
 * one column per schema property. TEXT, NUMBER, CHECKBOX and URL cells edit
 * in place; the rest stay read-only until M5-T05c. Order, filters and groups
 * are decided by the view on the server.
 */
export function CollectionGrid({
  pageId,
  spaceId,
  viewId,
}: {
  pageId: string
  spaceId: string
  viewId: string
}) {
  const { data: schemaData } = useCollectionSchema(pageId)
  const rowsQuery = useViewRows(pageId, viewId)
  const { toast } = useToast()
  const [addingColumn, setAddingColumn] = useState(false)
  const createRow = useCreateRow(pageId)

  const rows = flattenRows(rowsQuery.data?.pages)
  const titles = linkTitles(rowsQuery.data?.pages)
  const properties = schemaData?.schema.properties ?? []
  const total = rowsQuery.data?.pages[0]?.total

  const columns = useMemo<LegacyColumnDef<CollectionRow>[]>(
    () => [
      {
        id: 'title',
        header: 'Title',
        cell: ({ row }) => <TitleCell row={row.original} />,
      },
      ...properties.map<LegacyColumnDef<CollectionRow>>((property) => ({
        id: property.key,
        header: property.name,
        cell: ({ row }) => (
          <PropertyValue
            property={property}
            row={row.original}
            titles={titles}
            pageId={pageId}
            spaceId={spaceId}
            viewId={viewId}
          />
        ),
      })),
    ],
    [properties, titles, pageId, spaceId, viewId],
  )

  const table = useLegacyTable({ data: rows, columns, getCoreRowModel: getCoreRowModel() })
  const rowModel = table.getRowModel()
  const virtualRows = rowModel.rows

  const parentRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: virtualRows.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => ROW_HEIGHT,
    overscan: 10,
  })
  const items = virtualizer.getVirtualItems()
  const lastIndex = items.at(-1)?.index ?? -1

  // Append the next page as the end of the loaded rows comes into view.
  useEffect(() => {
    if (
      lastIndex >= virtualRows.length - FETCH_AHEAD &&
      rowsQuery.hasNextPage &&
      !rowsQuery.isFetchingNextPage
    ) {
      void rowsQuery.fetchNextPage()
    }
  }, [lastIndex, virtualRows.length, rowsQuery])

  if (rowsQuery.isError) return <p className="p-4 text-sm text-text-muted">Could not load rows.</p>

  const [headerGroup] = table.getHeaderGroups()

  return (
    <div className="flex flex-col gap-2" data-testid="collection-grid">
      <div className="flex items-center gap-1">
        <button
          type="button"
          className="rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text"
          data-testid="new-row-button"
          onClick={() =>
            createRow.mutate({ title: 'Untitled' }, { onError: () => toast('Could not add row') })
          }
        >
          + New row
        </button>
        <button
          type="button"
          className="rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text"
          data-testid="new-column-button"
          onClick={() => setAddingColumn(true)}
        >
          + New column
        </button>
      </div>
      <div
        ref={parentRef}
        className="max-h-[60vh] overflow-auto rounded-control border border-border"
        data-testid="grid-scroll"
      >
        <table className="w-full border-collapse text-left">
          <thead className="sticky top-0 z-10 bg-bg-subtle">
            <tr>
              {headerGroup.headers.map((header, index) => (
                <th
                  key={header.id}
                  className="border-b border-border px-2 py-1 text-xs font-semibold text-text-muted"
                  style={
                    index === 0
                      ? { width: TITLE_WIDTH, minWidth: TITLE_WIDTH }
                      : { width: COLUMN_WIDTH, minWidth: COLUMN_WIDTH }
                  }
                >
                  {flexRender(header.column.columnDef.header, header.getContext())}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {virtualRows.length === 0 && !rowsQuery.isFetching ? (
              <tr>
                <td
                  colSpan={columns.length}
                  className="px-2 py-3 text-sm text-text-muted"
                  data-testid="grid-empty"
                >
                  No rows yet
                </td>
              </tr>
            ) : (
              <>
                <tr aria-hidden style={{ height: items[0]?.start ?? 0 }} />
                {items.map((item) => {
                  const row = virtualRows[item.index]
                  return (
                    <tr
                      key={row.id}
                      data-row-id={row.original.id}
                      className="border-b border-border"
                    >
                      {row.getVisibleCells().map((cell) => (
                        <td key={cell.id} className="p-0">
                          {flexRender(cell.column.columnDef.cell, cell.getContext())}
                        </td>
                      ))}
                    </tr>
                  )
                })}
                <tr
                  aria-hidden
                  style={{
                    height: Math.max(0, virtualizer.getTotalSize() - (items.at(-1)?.end ?? 0)),
                  }}
                />
              </>
            )}
          </tbody>
        </table>
      </div>
      <div className="flex items-center justify-between text-xs text-text-muted">
        <span data-testid="row-count">
          {typeof total === 'number' && total > rows.length
            ? `${rows.length} of ${total} rows`
            : `${rows.length} ${rows.length === 1 ? 'row' : 'rows'}`}
        </span>
        {rowsQuery.isFetchingNextPage && <span>Loading more…</span>}
      </div>
      {addingColumn && schemaData && (
        <AddColumnDialog
          pageId={pageId}
          schema={schemaData.schema}
          etag={schemaData.etag}
          onClose={() => setAddingColumn(false)}
          onError={() => toast('Could not add column')}
        />
      )}
    </div>
  )
}
