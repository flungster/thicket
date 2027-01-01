import { useEffect, useMemo, useRef, useState, type PointerEvent } from 'react'
import { createPortal } from 'react-dom'
import { MoreHorizontal } from 'lucide-react'
import { useNavigate } from 'react-router'
import {
  DndContext,
  KeyboardSensor,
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
import { cn } from '../../lib/cn'
import { useToast } from '../../components/ui/toast'
import { Skeleton } from '../../components/ui/skeleton'
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
} from '../../components/ui/context-menu'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu'
import { ActionMenuItems } from '../actions/action-menu-items'
import { ROW_ACTIONS, ROW_MENU, resolveMenu, type RowActionTarget } from '../actions/registry'
import { blockClickAfterDrag, releaseClick } from '../tree/dnd'
import { AddColumnDialog } from './add-column'
import { ColumnMenu } from './column-menu'
import {
  clampWidth,
  columnsFromDefinition,
  ColumnsMenu,
  SortableHeaderCell,
  type ViewColumn,
  COLUMN_WIDTH,
} from './columns'
import {
  flattenRows,
  linkTitles,
  useCollectionSchema,
  useCreateRow,
  useDeleteCollectionRow,
  useDuplicateRow,
  useMoveRow,
  useSaveViewDefinition,
  useViewGroups,
  useViewRows,
  type SchemaProperty,
  type ViewDefinition,
} from './api'
import { GroupSection } from './grouped'
import { ParkedTable, UnlistedRow, unlisted, useRowParking, withTitles } from './parking'
import { RowTracking } from './row-tracking'
import type { FilterNode } from './filter-menu'
import { prefillFromFilter } from './prefill'
import { PropertyValue, TITLE_WIDTH, TitleCell } from './cells'

type CollectionRow = components['schemas']['CollectionRow']
type CollectionView = components['schemas']['CollectionView']

// V1.2: 40px table rows (docs/design/v1.2/screens/after-collection.png).
const ROW_HEIGHT = 40
// Fetch the next 200-row page once this many rows stay visible (COL§8).
const FETCH_AHEAD = 20

/**
 * SortableRow is one grid row that can drag to reorder (COL§6, pointer only)
 * and carries the Row menu (FE§8.3): right click, Shift+F10 and long press
 * open ROW_MENU against the row. Radix's ContextMenuTrigger cannot wrap a
 * <tr> (its span would break the table), so the menu anchors to a hidden
 * trigger whose position stands in for the pointer.
 *
 * Only the listeners are spread: dnd-kit's attributes would replace the row's
 * table semantics. The activator node is set to the tr itself (FE§7): it can
 * never be focused, so Enter or Space bubbling up from a cell cannot start a
 * keyboard drag on the row. Rows stay plain until the view allows reordering.
 */
function SortableRow({
  rowId,
  row,
  enabled,
  canEdit,
  children,
}: {
  rowId: string
  row: Pick<CollectionRow, 'id' | 'title'>
  enabled: boolean
  canEdit: boolean
  children: ReactNode
}) {
  const { listeners, setActivatorNodeRef, setNodeRef, transform, transition, isDragging } =
    useSortable({
      id: rowId,
      disabled: !enabled,
    })
  const { toast } = useToast()
  const navigate = useNavigate()
  const deleteRow = useDeleteCollectionRow()
  const duplicateRow = useDuplicateRow()
  const [menuOpen, setMenuOpen] = useState(false)
  const triggerRef = useRef<HTMLSpanElement>(null)
  const longPress = useRef(0)

  // A synthetic contextmenu on the hidden trigger opens the menu at
  // (x, y), exactly as a right click there would.
  const openMenuAt = (x: number, y: number) => {
    triggerRef.current?.dispatchEvent(
      new MouseEvent('contextmenu', {
        bubbles: true,
        cancelable: true,
        clientX: x,
        clientY: y,
      }),
    )
  }

  const clearLongPress = () => window.clearTimeout(longPress.current)
  const startLongPress = (event: React.PointerEvent) => {
    // Mouse users have the right click; a hold is a touch or pen gesture.
    if (event.pointerType === 'mouse') return
    clearLongPress()
    const { clientX, clientY } = event
    longPress.current = window.setTimeout(() => openMenuAt(clientX, clientY), 700)
  }

  const dragListeners = (enabled ? listeners : undefined) ?? {}
  const target: RowActionTarget = {
    row,
    canEdit,
    ops: {
      notify: toast,
      open: () => navigate(`/p/${rowId}`),
      duplicateRow: () => duplicateRow.mutate(rowId),
      deleteRow: () => deleteRow.mutate(rowId, { onError: () => toast('Could not delete row') }),
    },
  }
  const menuEmpty = resolveMenu(ROW_MENU, target, ROW_ACTIONS).length === 0

  return (
    <>
      <tr
        ref={(node) => {
          setNodeRef(node)
          setActivatorNodeRef(node)
        }}
        data-row-id={rowId}
        data-row-drag={enabled || undefined}
        className={cn(
          'border-border h-10 border-b hover:bg-bg-hover',
          enabled ? 'cursor-grab' : undefined,
        )}
        style={{
          transform: CSS.Transform.toString(transform),
          transition,
          ...(isDragging ? { opacity: 0.5 } : {}),
        }}
        {...dragListeners}
        onContextMenu={(event) => {
          // FE§8.2: Shift+right-click keeps the browser's menu.
          if (event.shiftKey) return
          // Cell editors and portaled popovers keep the browser's own menu.
          const target = event.target as HTMLElement | null
          if (!target || !event.currentTarget.contains(target)) return
          if (target.closest('input, textarea, select, [contenteditable]')) return
          event.preventDefault()
          openMenuAt(event.clientX, event.clientY)
        }}
        onKeyDownCapture={(event) => {
          // FE§8.2: Shift+F10 opens the app menu at the row — but not from a
          // cell editor or a popover outside this row.
          if (event.key !== 'F10' || !event.shiftKey) return
          const tr = event.currentTarget as HTMLElement
          const target = event.target instanceof HTMLElement ? event.target : null
          if (!target || !tr.contains(target)) return
          if (target.closest('input, textarea, select, [contenteditable]')) return
          event.preventDefault()
          const rect = tr.getBoundingClientRect()
          openMenuAt(rect.left, rect.bottom)
        }}
        onPointerDown={(event) => {
          startLongPress(event)
          dragListeners.onPointerDown?.(event)
        }}
        onPointerMove={(event) => {
          clearLongPress()
          dragListeners.onPointerMove?.(event)
        }}
        onPointerUp={(event) => {
          clearLongPress()
          dragListeners.onPointerUp?.(event)
        }}
        onPointerCancel={(event) => {
          clearLongPress()
          dragListeners.onPointerCancel?.(event)
        }}
      >
        {children}
      </tr>
      {!menuEmpty && (
        <ContextMenu open={menuOpen} onOpenChange={setMenuOpen}>
          {/* The hidden trigger is portaled out of the <tbody>, which may only
              hold rows (R9-F13). display:none is fine: Radix anchors through a
              virtual rect at the point of the last contextmenu event. */}
          {createPortal(
            <ContextMenuTrigger ref={triggerRef} className="hidden" aria-hidden tabIndex={-1} />,
            document.body,
          )}
          <ContextMenuContent>
            <ActionMenuItems
              list={ROW_MENU}
              target={target}
              actions={ROW_ACTIONS}
              item={ContextMenuItem}
              separator={ContextMenuSeparator}
            />
          </ContextMenuContent>
        </ContextMenu>
      )}
    </>
  )
}

/**
 * The row's ⋯ button (R9-F24): it opens ROW_MENU like right click, Shift+F10
 * and long press (FE§8.2), drawn from the same action list, and is hidden
 * when that menu resolves to nothing (FE§8.2). It lives in the title cell,
 * because a <tr> may only hold cells (R9-F13).
 */
function RowMenuButton({
  rowId,
  row,
  canEdit,
}: {
  rowId: string
  row: Pick<CollectionRow, 'id' | 'title'>
  canEdit: boolean
}) {
  const navigate = useNavigate()
  const deleteRowMutation = useDeleteCollectionRow()
  const duplicateRowMutation = useDuplicateRow()
  const { toast } = useToast()
  const target: RowActionTarget = {
    row,
    canEdit,
    ops: {
      notify: toast,
      open: () => navigate(`/p/${rowId}`),
      duplicateRow: () => duplicateRowMutation.mutate(rowId),
      deleteRow: () =>
        deleteRowMutation.mutate(rowId, { onError: () => toast('Could not delete row') }),
    },
  }
  if (resolveMenu(ROW_MENU, target, ROW_ACTIONS).length === 0) return null
  return (
    <DropdownMenu>
      {/* A hold or drag on the button must not reach the row's own listeners. */}
      <DropdownMenuTrigger
        className="rounded px-1 text-text-muted hover:text-text focus-visible:outline-none"
        aria-label="Row menu"
        data-testid="row-menu-button"
        onPointerDown={(event) => event.stopPropagation()}
      >
        <MoreHorizontal className="h-4 w-4" aria-hidden />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start">
        <ActionMenuItems
          list={ROW_MENU}
          target={target}
          actions={ROW_ACTIONS}
          item={DropdownMenuItem}
          separator={DropdownMenuSeparator}
        />
      </DropdownMenuContent>
    </DropdownMenu>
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
  override?: Partial<ViewDefinition> | null
}) {
  const { data: schemaData } = useCollectionSchema(pageId)
  // The server answers the COL§3 document as JSON; read it typed.
  const saved = view.definition as ViewDefinition
  // A grouped view (COL§3.1) renders one section per group; the flat rows
  // query only runs for the ungrouped grid. The draft replaces the saved value
  // whole — a null groupBy (chosen "No grouping") must not fall back to the
  // saved one, as filterDoc does.
  const groupBy = (override ? override.groupBy : saved.groupBy) ?? null
  const rowsQuery = useViewRows(pageId, view.id, override ?? undefined, !groupBy)
  const groupsQuery = useViewGroups(pageId, view.id, override ?? undefined, Boolean(groupBy))
  const { toast } = useToast()
  const [addingColumn, setAddingColumn] = useState(false)
  const saveDefinition = useSaveViewDefinition(pageId, view.id) // one queue per view.

  const rows = useMemo(() => flattenRows(rowsQuery.data?.pages), [rowsQuery.data])
  const titles = useMemo(() => linkTitles(rowsQuery.data?.pages), [rowsQuery.data])
  const properties = schemaData?.schema.properties ?? []
  const total = rowsQuery.data?.pages[0]?.total
  const rowIds = useMemo(() => new Set(rows.map((r) => r.id)), [rows])
  // Manual order is off when the view sorts (COL§6); a sorted view is read-only
  // for row order, viewers never reorder. The draft's sort counts too, and
  // grouped sections have no manual order to drag within.
  const sortLength = (override?.sort ?? saved.sort)?.length ?? 0
  const canDragRows = canEdit && sortLength === 0 && !groupBy

  // The draft's filter replaces the saved one whole: null (cleared) means no
  // filter, not "fall back to the saved one".
  const filterDoc: FilterNode | null | undefined = override ? override.filter : saved.filter
  const {
    changed,
    titles: parkedTitles,
    track,
  } = useRowParking({
    pageId,
    viewId: view.id,
    saved,
    override: override ?? undefined,
  })
  const createRow = useCreateRow(pageId, track)
  const extraRows = unlisted(changed, rows)
  const rowTitles = useMemo(() => withTitles(titles, parkedTitles), [titles, parkedTitles])

  // Column layout: the saved definition, overridden by local changes until
  // they save (viewers never save). Resets when the view changes.
  const savedColumns = useMemo(
    () => columnsFromDefinition(saved.columns, properties),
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
            ...saved,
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

  // Arrow keys on a focused resize handle step the width by 20px (FE§7).
  const onResizeStep = (key: string, delta: number) => {
    applyLayout(
      layout.map((c) => (c.key === key ? { ...c, width: clampWidth(widthOf(key) + delta) } : c)),
    )
  }

  // Header drag to reorder (dnd-kit, like the sidebar tree); KeyboardSensor lets
  // focused headers reorder with Space and the arrows (FE§7).
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(KeyboardSensor),
  )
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
          canEdit={canEdit} // every cell displays only for viewers.
        />
      ),
    })),
  ]

  const columns = makeColumns(rowTitles)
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
      {canEdit && (
        <>
          <button
            type="button"
            className="rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            data-testid="new-row-button"
            onClick={() =>
              createRow.mutate(
                {
                  title: prefill.title ?? 'Untitled',
                  properties:
                    Object.keys(prefill.properties).length > 0 ? prefill.properties : undefined,
                },
                { onError: () => toast('Could not add row') },
              )
            }
          >
            + New row
          </button>
          <button
            type="button"
            className="rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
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
    const parked = changed.filter(({ matches }) => !matches)
    // A row added from the toolbar belongs to no section, and a section goes
    // when its last matching row does.
    const sectionless = parked.filter(({ origin }) => !groups.some((g) => g.value === origin))
    return (
      <RowTracking.Provider value={track}>
        <div className="flex flex-col gap-2" data-testid="collection-grid">
          {toolbar}
          {sectionless.length > 0 && (
            <ParkedTable
              parked={sectionless}
              properties={visibleProperties}
              titles={parkedTitles}
              pageId={pageId}
              spaceId={spaceId}
              canEdit={canEdit}
              widthOf={widthOf}
            />
          )}
          {groupsQuery.isError ? (
            <p className="p-4 text-sm text-text-muted">Could not load groups.</p>
          ) : groupsQuery.isLoading ? (
            <div className="p-4">
              <Skeleton label="Loading groups" />
            </div>
          ) : groups.length === 0 ? (
            sectionless.length === 0 && (
              <p className="p-4 text-sm text-text-muted" data-testid="grid-empty">
                {canEdit ? 'No rows yet. Add one with + New row above.' : 'No rows yet.'}
              </p>
            )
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
                  parked={parked.filter(({ origin }) => origin === group.value)}
                  parkedTitles={parkedTitles}
                  track={track}
                  properties={visibleProperties}
                  spaceId={spaceId}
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
      </RowTracking.Provider>
    )
  }

  const [headerGroup] = table.getHeaderGroups()

  return (
    <RowTracking.Provider value={track}>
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
                          onResizeStep={onResizeStep}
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
                {virtualRows.length === 0 && !rowsQuery.isFetching && extraRows.length === 0 ? (
                  <tr>
                    <td
                      colSpan={columns.length}
                      className="px-2 py-3 text-sm text-text-muted"
                      data-testid="grid-empty"
                    >
                      {canEdit ? 'No rows yet. Add one with + New row above.' : 'No rows yet.'}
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
                          <SortableRow
                            key={row.id}
                            rowId={row.original.id}
                            row={row.original}
                            enabled={canDragRows}
                            canEdit={canEdit}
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
                                {/* The title cell carries the row's ⋯ button (R9-F24). */}
                                {cell.column.id === 'title' ? (
                                  <div className="flex items-center">
                                    <RowMenuButton
                                      rowId={row.original.id}
                                      row={row.original}
                                      canEdit={canEdit}
                                    />
                                    <div className="min-w-0 flex-1">
                                      {typeof cell.column.columnDef.cell === 'function'
                                        ? cell.column.columnDef.cell(cell.getContext())
                                        : cell.column.columnDef.cell}
                                    </div>
                                  </div>
                                ) : typeof cell.column.columnDef.cell === 'function' ? (
                                  cell.column.columnDef.cell(cell.getContext())
                                ) : (
                                  cell.column.columnDef.cell
                                )}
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
                    {extraRows.map(({ row, matches }) => (
                      <UnlistedRow
                        matches={matches}
                        key={row.id}
                        row={row}
                        properties={visibleProperties}
                        titles={rowTitles}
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
          </div>
        </DndContext>
        <div className="flex items-center justify-between text-xs text-text-muted">
          <span className="flex items-center gap-2">
            <span data-testid="row-count">
              {typeof total === 'number' && total > rows.length
                ? `${rows.length} of ${total} rows`
                : `${rows.length} ${rows.length === 1 ? 'row' : 'rows'}`}
            </span>
            {typeof total === 'number' && total > 10_000 && (
              // COL§8: the row limit is soft, but large collections are slow.
              <span data-testid="row-count-warning">Over 10,000 rows</span>
            )}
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
    </RowTracking.Provider>
  )
}
