import { useEffect, useMemo, useRef, useState, type PointerEvent } from 'react'
import {
  DndContext,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import { SortableContext, horizontalListSortingStrategy } from '@dnd-kit/sortable'
import { arrayMove } from '@dnd-kit/sortable'
import { flexRender } from '@tanstack/react-table'
import { getCoreRowModel, useLegacyTable, type LegacyColumnDef } from '@tanstack/react-table/legacy'
import { useVirtualizer } from '@tanstack/react-virtual'
import type { components } from '../../api/schema'
import { useToast } from '../../components/ui/toast'
import { AddColumnDialog } from './add-column'
import { ColumnMenu } from './column-menu'
import {
  clampWidth,
  columnsFromDefinition,
  ColumnsMenu,
  SortableHeaderCell,
  type ViewColumn,
} from './columns'
import {
  flattenRows,
  linkTitles,
  useCollectionSchema,
  useCreateRow,
  useSaveViewDefinition,
  useViewRows,
  type SchemaProperty,
} from './api'
import { PropertyValue, TitleCell } from './cells'

type CollectionRow = components['schemas']['CollectionRow']
type CollectionView = components['schemas']['CollectionView']

const ROW_HEIGHT = 33
const TITLE_WIDTH = 280
const COLUMN_WIDTH = 160
// Fetch the next 200-row page once this many rows stay visible (COL§8).
const FETCH_AHEAD = 20

/**
 * CollectionGrid is the table view (M5-T05b): the column and row model come
 * from TanStack Table, the row window from TanStack Virtual (COL§8), and
 * pages of 200 rows append while scrolling. The fixed Title column precedes
 * the view's columns (COL§3 `columns`): headers drag to reorder, the right
 * edge resizes (60–800px), and the Columns menu toggles visibility. Editors
 * save the layout to the view at once; viewers keep it local (COL§3.2).
 */
export function CollectionGrid({
  pageId,
  spaceId,
  view,
  canEdit,
}: {
  pageId: string
  spaceId: string
  view: CollectionView
  canEdit: boolean
}) {
  const { data: schemaData } = useCollectionSchema(pageId)
  const rowsQuery = useViewRows(pageId, view.id)
  const { toast } = useToast()
  const [addingColumn, setAddingColumn] = useState(false)
  const createRow = useCreateRow(pageId)
  const saveDefinition = useSaveViewDefinition(pageId)

  const rows = flattenRows(rowsQuery.data?.pages)
  const titles = linkTitles(rowsQuery.data?.pages)
  const properties = schemaData?.schema.properties ?? []
  const total = rowsQuery.data?.pages[0]?.total

  // Column layout: the saved definition, overridden by local changes until
  // they save (viewers never save). Resets when the view changes.
  const savedColumns = useMemo(
    () => columnsFromDefinition(view.definition.columns, properties),
    [view.definition, properties],
  )
  const [localLayout, setLocalLayout] = useState<ViewColumn[] | null>(null)
  useEffect(() => setLocalLayout(null), [view.id])
  const layout = localLayout ?? savedColumns

  const applyLayout = (next: ViewColumn[]) => {
    setLocalLayout(next)
    if (canEdit) {
      saveDefinition.mutate(
        {
          view,
          definition: {
            ...view.definition,
            columns: next.map((c) => (c.width === undefined ? { key: c.key } : { ...c })),
          },
        },
        { onError: () => toast('Could not save the view') },
      )
    }
  }

  const widthOf = (key: string): number => layout.find((c) => c.key === key)?.width ?? COLUMN_WIDTH

  // Live resize preview; the layout updates when the pointer is released.
  const [preview, setPreview] = useState<{ key: string; width: number } | null>(null)
  const previewRef = useRef<{ key: string; width: number } | null>(null)
  const onResizeStart = (event: PointerEvent, key: string) => {
    event.preventDefault()
    const start = { x: event.clientX, width: widthOf(key) }
    const move = (e: globalThis.PointerEvent) => {
      const next = { key, width: clampWidth(start.width + e.clientX - start.x) }
      previewRef.current = next
      setPreview(next)
    }
    const up = () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      const finished = previewRef.current
      previewRef.current = null
      setPreview(null)
      if (finished) {
        applyLayout(
          layout.map((c) => (c.key === finished.key ? { ...c, width: finished.width } : c)),
        )
      }
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
  }

  // Header drag to reorder (dnd-kit, like the sidebar tree).
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 6 } }))
  const onDragEnd = (event: DragEndEvent) => {
    const { active, over } = event
    if (!over || active.id === over.id) return
    const from = layout.findIndex((c) => c.key === active.id)
    const to = layout.findIndex((c) => c.key === over.id)
    if (from < 0 || to < 0) return
    applyLayout(arrayMove(layout, from, to))
  }

  const byKey = useMemo(() => new Map(properties.map((p) => [p.key, p])), [properties])
  const visibleProperties = useMemo(
    () => layout.map((c) => byKey.get(c.key)).filter((p): p is SchemaProperty => Boolean(p)),
    [layout, byKey],
  )

  const columns = useMemo<LegacyColumnDef<CollectionRow>[]>(
    () => [
      {
        id: 'title',
        header: 'Title',
        cell: ({ row }) => <TitleCell row={row.original} />,
      },
      ...visibleProperties.map<LegacyColumnDef<CollectionRow>>((property) => ({
        id: property.key,
        header: property.name,
        cell: ({ row }) => (
          <PropertyValue
            property={property}
            row={row.original}
            titles={titles}
            pageId={pageId}
            spaceId={spaceId}
            viewId={view.id}
          />
        ),
      })),
    ],
    [visibleProperties, titles, pageId, spaceId, view.id],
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
        <ColumnsMenu
          properties={properties}
          visible={new Set(layout.map((c) => c.key))}
          onToggle={(key, show) =>
            applyLayout(show ? [...layout, { key }] : layout.filter((c) => c.key !== key))
          }
        />
      </div>
      <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={onDragEnd}>
        <div
          ref={parentRef}
          className="max-h-[60vh] overflow-auto rounded-control border border-border"
          data-testid="grid-scroll"
        >
          <table className="w-full border-collapse text-left">
            <thead className="sticky top-0 z-10 bg-bg-subtle">
              <tr>
                <SortableContext
                  items={layout.map((c) => c.key)}
                  strategy={horizontalListSortingStrategy}
                >
                  {headerGroup.headers.map((header) => {
                    const property = byKey.get(header.id)
                    return header.index === 0 ? (
                      <th
                        key={header.id}
                        className="border-b border-border bg-bg-subtle px-2 py-1 text-left text-xs font-semibold text-text-muted"
                        style={{ width: TITLE_WIDTH, minWidth: TITLE_WIDTH }}
                      >
                        {flexRender(header.column.columnDef.header, header.getContext())}
                      </th>
                    ) : (
                      <SortableHeaderCell
                        key={header.id}
                        columnId={header.id}
                        width={preview?.key === header.id ? preview.width : widthOf(header.id)}
                        onResizeStart={onResizeStart}
                        label={byKey.get(header.id)?.name}
                      >
                        <span className="flex items-center gap-1">
                          <span className="truncate">
                            {flexRender(header.column.columnDef.header, header.getContext())}
                          </span>
                          {/* The menu lives outside the column def: TanStack would treat a
                              function header as a component and remount it on every
                              schema change, dropping the menu's dialog state. */}
                          {canEdit && property && (
                            <ColumnMenu property={property} pageId={pageId} />
                          )}
                        </span>
                      </SortableHeaderCell>
                    )
                  })}
                </SortableContext>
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
                          <td
                            key={cell.id}
                            className="max-w-0 truncate p-0"
                            style={
                              cell.column.id === 'title'
                                ? { width: TITLE_WIDTH, minWidth: TITLE_WIDTH }
                                : { width: widthOf(cell.column.id) }
                            }
                          >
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
      </DndContext>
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
