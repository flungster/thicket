import { useEffect, useMemo, useRef, useState, type PointerEvent } from 'react'
import {
  DndContext,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import {
  SortableContext,
  horizontalListSortingStrategy,
  verticalListSortingStrategy,
  useSortable,
} from '@dnd-kit/sortable'
import { arrayMove } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { flexRender } from '@tanstack/react-table'
import { getCoreRowModel, useLegacyTable, type LegacyColumnDef } from '@tanstack/react-table/legacy'
import { useVirtualizer } from '@tanstack/react-virtual'
import type { ReactNode } from 'react'
import type { components } from '../../api/schema'
import { useToast } from '../../components/ui/toast'
import { blockClickAfterDrag, releaseClick } from '../tree/dnd'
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
  useMoveRow,
  useParkedRows,
  useSaveViewDefinition,
  useViewGroups,
  useViewRows,
  type SchemaProperty,
} from './api'
import { GroupSection } from './grouped'
import type { FilterNode } from './filter-menu'
import { prefillFromFilter } from './prefill'
import { PropertyValue, TitleCell } from './cells'

type CollectionRow = components['schemas']['CollectionRow']
type CollectionView = components['schemas']['CollectionView']

const ROW_HEIGHT = 33
const TITLE_WIDTH = 280
const COLUMN_WIDTH = 160
// Fetch the next 200-row page once this many rows stay visible (COL§8).
const FETCH_AHEAD = 20

/**
 * SortableRow is one grid row that can drag to reorder (COL§6). Only the
 * listeners are spread: dnd-kit's attributes would replace the row's table
 * semantics. Rows stay plain until the view allows reordering.
 */
function SortableRow({
  rowId,
  enabled,
  children,
}: {
  rowId: string
  enabled: boolean
  children: ReactNode
}) {
  const { listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id: rowId,
    disabled: !enabled,
  })
  return (
    <tr
      ref={setNodeRef}
      data-row-id={rowId}
      data-row-drag={enabled || undefined}
      className={enabled ? 'cursor-grab border-b border-border' : 'border-b border-border'}
      style={{
        transform: CSS.Transform.toString(transform),
        transition,
        ...(isDragging ? { opacity: 0.5 } : {}),
      }}
      {...(enabled ? listeners : {})}
    >
      {children}
    </tr>
  )
}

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
  override,
}: {
  pageId: string
  spaceId: string
  view: CollectionView
  canEdit: boolean
  /** Local draft of filter/sort/groupBy, queried on top of the saved view. */
  override?: Record<string, unknown> | null
}) {
  const { data: schemaData } = useCollectionSchema(pageId)
  // A grouped view (COL§3.1) renders one section per group; the flat rows
  // query only runs for the ungrouped grid. The draft replaces the saved value
  // whole — a null groupBy (chosen "No grouping") must not fall back to the
  // saved one, as filterDoc does (R6-F32).
  const groupBy = (override ? override.groupBy : view.definition.groupBy) as string | null
  const rowsQuery = useViewRows(pageId, view.id, override ?? undefined, !groupBy)
  const groupsQuery = useViewGroups(pageId, view.id, override ?? undefined, Boolean(groupBy))
  const { toast } = useToast()
  const [addingColumn, setAddingColumn] = useState(false)
  const createRow = useCreateRow(pageId)
  const saveDefinition = useSaveViewDefinition(pageId, view.id) // one queue per view (R6-F24).

  const rows = useMemo(() => flattenRows(rowsQuery.data?.pages), [rowsQuery.data])
  const titles = useMemo(() => linkTitles(rowsQuery.data?.pages), [rowsQuery.data])
  const properties = schemaData?.schema.properties ?? []
  const total = rowsQuery.data?.pages[0]?.total
  const rowIds = useMemo(() => new Set(rows.map((r) => r.id)), [rows])
  // Manual order is off when the view sorts (COL§6); a sorted view is read-only
  // for row order, viewers never reorder. The draft's sort counts too, and
  // grouped sections have no manual order to drag within.
  const sortLength =
    ((override?.sort ?? view.definition.sort) as unknown[] | undefined)?.length ?? 0
  const canDragRows = canEdit && sortLength === 0 && !groupBy

  // COL§3.3: a new or edited row that no longer matches the view's filter
  // stays where it is, with a note, until a reload or a view change. A row
  // that vanishes from the results after an edit is parked; with no filter
  // nothing vanishes on its own, so nothing is parked.
  // The draft's filter replaces the saved one whole: a null draft filter
  // (cleared) means no filter, not "fall back to the saved one".
  const filterDoc = (override ? override.filter : view.definition.filter) as
    FilterNode | null | undefined
  const [parked, setParked] = useState<CollectionRow[]>([])
  // Rows this view created (COL§3.3): when the filter excludes them they never
  // reach the query results, so state (not seenRef) holds their live copy and
  // reruns the parking effect right away.
  const [created, setCreated] = useState<CollectionRow[]>([])
  const seenRef = useRef(new Map<string, CollectionRow>())
  // The filter the previous effect run saw: rows that vanish because the
  // filter itself changed are filtered out, not parked — only rows that were
  // new or edited while a filter was in place stay (COL§3.3). The draft
  // replaces the object on every render, so compare by serialized form (COL§3.2).
  const filterKey = JSON.stringify(filterDoc ?? null)
  const filterRef = useRef(filterKey)
  useEffect(() => {
    setParked([]) // a view change clears the parking lot (COL§3.3)...
    setCreated([]) // ... and forgets this view's rows.
  }, [view.id])
  useEffect(() => {
    const currentIds = new Set(rows.map((r) => r.id))
    if (filterKey !== filterRef.current) {
      // same form, new object: not a change.
      filterRef.current = filterKey
      setParked((prev) => (prev.length === 0 ? prev : []))
    } else if (filterDoc) {
      // Computed here, not in the updater: the updater runs after this effect
      // has already replaced seenRef with the current rows. Edited-out rows come
      // from seenRef; created ones never entered it, so both lists are checked.
      const vanished = [...seenRef.current.values()].filter((r) => !currentIds.has(r.id))
      const createdMissing = created.filter((r) => !currentIds.has(r.id))
      setParked((prev) => {
        // Parked rows stay parked until they match again; an edited-out row can sit in both
        // vanished and createdMissing, so dedupe by id across the merge.
        const kept = prev.filter((p) => !currentIds.has(p.id))
        const known = new Set(kept.map((p) => p.id)) // skipped if already kept or added...
        const fresh: CollectionRow[] = []
        for (const v of [...vanished, ...createdMissing]) {
          if (!known.has(v.id)) known.add(v.id)
          else continue // ... by an earlier copy.
          fresh.push(v)
        }
        if (fresh.length === 0 && kept.length === prev.length) return prev
        return [...kept, ...fresh]
      })
    } else {
      // Without a filter nothing is parked.
      setParked((prev) => (prev.length === 0 ? prev : []))
    }
    const seen = new Map<string, CollectionRow>()
    for (const r of rows) seen.set(r.id, r)
    seenRef.current = seen
  }, [rows, filterDoc, created])

  // The parked copies above are snapshots: refresh them with a rowIds query
  // that carries no view, so the filter is not applied (COL§3.3).
  const parkedIds = useMemo(() => parked.map((r) => r.id), [parked])
  const freshQuery = useParkedRows(pageId, parkedIds)
  const freshById = useMemo(
    () => new Map((freshQuery.data ?? []).map((r) => [r.id, r])),
    [freshQuery.data],
  )
  const parkedRows = useMemo(
    () => parked.map((r) => freshById.get(r.id) ?? r), // the snapshot stands until then.
    [parked, freshById],
  )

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

  // A schema column added elsewhere joins this view's layout if it is not in
  // it yet; other saved views stay as they are (hidden = absent, COL§3).
  const showColumn = (key: string) => {
    if (!layout.some((c) => c.key === key)) applyLayout([...layout, { key }])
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
  const moveRow = useMoveRow(pageId)
  const onDragEnd = (event: DragEndEvent) => {
    const { active, over } = event
    if (!over || active.id === over.id) return
    // Row drag: reorder among the collection's children (COL§6). Moving down
    // lands after the target, moving up before it.
    if (rowIds.has(String(active.id))) {
      const target = String(over.id)
      if (!rowIds.has(target)) return
      const from = rows.findIndex((r) => r.id === String(active.id))
      const to = rows.findIndex((r) => r.id === target)
      moveRow.mutate(
        { id: String(active.id), body: from < to ? { afterId: target } : { beforeId: target } },
        { onError: () => toast('Could not reorder row') },
      )
      return
    }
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

  // The column model, built once per render for the flat grid and again per
  // group with that group's page-link titles (M5-T06c).
  const makeColumns = (rowTitles: Map<string, string>): LegacyColumnDef<CollectionRow>[] => [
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
          titles={rowTitles}
          pageId={pageId}
          spaceId={spaceId}
          viewId={view.id}
          canEdit={canEdit} // every cell displays only for viewers (R6-F26).
        />
      ),
    })),
  ]

  const columns = makeColumns(titles)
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

  // COL§3.3: a new row takes its values from the filter's clear EQ /
  // MULTI_SELECT CONTAINS values (the draft counts), and the title when the
  // filter fixes one.
  const prefill = prefillFromFilter(filterDoc, byKey)

  const toolbar = (
    <div className="flex items-center gap-1">
      {canEdit && ( // viewers never see row or column creation (R6-F26)...
        <>
          <button
            type="button"
            className="rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text"
            data-testid="new-row-button"
            onClick={() =>
              createRow.mutate(
                {
                  title: prefill.title ?? 'Untitled',
                  properties:
                    Object.keys(prefill.properties).length > 0 ? prefill.properties : undefined,
                },
                {
                  onError: () => toast('Could not add row'),
                  // COL§3.3: remember the live copy so it can be parked right away when
                  // the filter excludes the new row from every query.
                  onSuccess: (row) => {
                    setCreated((prev) => [...prev, row as CollectionRow])
                  },
                },
              )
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
        </>
      )}
      <ColumnsMenu
        properties={properties}
        visible={new Set(layout.map((c) => c.key))}
        onToggle={(key, show) =>
          applyLayout(show ? [...layout, { key }] : layout.filter((c) => c.key !== key))
        }
      />
    </div>
  )

  // Grouped views (M5-T06c, COL§3.1): one section per group, each with its
  // own rows query, true total and loading state.
  if (groupBy) {
    const groupProperty = byKey.get(groupBy)
    const groups = groupsQuery.data ?? []
    return (
      <div className="flex flex-col gap-2" data-testid="collection-grid">
        {toolbar}
        {groupsQuery.isError ? (
          <p className="p-4 text-sm text-text-muted">Could not load groups.</p>
        ) : groupsQuery.isLoading ? (
          <p className="p-4 text-sm text-text-muted">Loading groups…</p>
        ) : groups.length === 0 ? (
          <p className="p-4 text-sm text-text-muted" data-testid="grid-empty">
            No rows yet
          </p>
        ) : (
          <div className="flex flex-col gap-3">
            {groups.map((group) => (
              <GroupSection
                key={group.value ?? 'none'}
                group={group}
                property={groupProperty}
                groupKey={groupBy}
                pageId={pageId}
                canEdit={canEdit}
                prefill={prefill}
                viewId={view.id}
                definition={override ?? undefined}
                makeColumns={makeColumns}
                widthOf={widthOf}
              />
            ))}
          </div>
        )}
        {addingColumn && schemaData && (
          <AddColumnDialog
            pageId={pageId}
            schema={schemaData.schema}
            etag={schemaData.etag}
            onClose={() => setAddingColumn(false)}
            onError={() => toast('Could not add column')}
            onAdded={(key) => showColumn(key)}
          />
        )}
      </div>
    )
  }

  const [headerGroup] = table.getHeaderGroups()

  return (
    <div className="flex flex-col gap-2" data-testid="collection-grid">
      {toolbar}
      <DndContext
        sensors={sensors}
        collisionDetection={closestCenter}
        onDragStart={blockClickAfterDrag}
        onDragCancel={releaseClick}
        onDragEnd={(event) => {
          releaseClick()
          onDragEnd(event)
        }}
      >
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
              {virtualRows.length === 0 && !rowsQuery.isFetching && parked.length === 0 ? (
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
                  <SortableContext
                    items={rows.map((r) => r.id)}
                    strategy={verticalListSortingStrategy}
                  >
                    {items.map((item) => {
                      const row = virtualRows[item.index]
                      return (
                        <SortableRow key={row.id} rowId={row.original.id} enabled={canDragRows}>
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
                        </SortableRow>
                      )
                    })}
                  </SortableContext>
                  <tr
                    aria-hidden
                    style={{
                      height: Math.max(0, virtualizer.getTotalSize() - (items.at(-1)?.end ?? 0)),
                    }}
                  />
                  {/* COL§3.3: rows that stopped matching the filter stay visible, with every
                      cell still editable and the note under the title, until a reload or a
                      view change. */}
                  {parkedRows.map((row) => (
                    <tr
                      key={row.id}
                      data-row-id={row.id}
                      data-parked="true"
                      className="border-b border-border opacity-70"
                    >
                      <td
                        className="px-2 py-1"
                        style={{ width: TITLE_WIDTH, minWidth: TITLE_WIDTH }}
                      >
                        <TitleCell row={row} />
                        <p className="mt-0.5 text-xs text-text-muted" data-testid="row-filter-note">
                          This row doesn't match the current filter
                        </p>
                      </td>
                      {visibleProperties.map((property) => (
                        <td
                          key={property.key}
                          className="max-w-0 truncate p-0"
                          style={{ width: widthOf(property.key) }}
                        >
                          <PropertyValue
                            property={property}
                            row={row}
                            titles={titles}
                            pageId={pageId}
                            spaceId={spaceId}
                            viewId={view.id}
                            canEdit={canEdit}
                          />
                        </td>
                      ))}
                    </tr>
                  ))}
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
          onAdded={(key) => showColumn(key)}
        />
      )}
    </div>
  )
}
