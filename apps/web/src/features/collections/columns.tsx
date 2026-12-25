import { useSortable } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import type { PointerEvent, ReactNode } from 'react'
import { Popover, PopoverContent, PopoverTrigger } from '../../components/ui/popover'
import type { SchemaProperty } from './api'

/** One entry of a view's `columns` (COL§3): key plus optional width. */
export interface ViewColumn {
  key: string
  width?: number
}

export const MIN_COLUMN_WIDTH = 60
export const MAX_COLUMN_WIDTH = 800

/** clampWidth keeps a width inside the 60–800px the server allows (COL§3). */
export function clampWidth(width: number): number {
  return Math.min(MAX_COLUMN_WIDTH, Math.max(MIN_COLUMN_WIDTH, Math.round(width)))
}

/**
 * columnsFromDefinition resolves the visible columns of a view:
 * - no `columns` in the definition (or not a list): every schema property,
 *   in schema order;
 * - a list: exactly the listed keys, in list order, filtered to properties
 *   that still exist (hidden = absent, COL§3).
 * The `title` key is the fixed page-title column and never part of the list.
 */
export function columnsFromDefinition(
  columns: unknown,
  properties: SchemaProperty[],
): ViewColumn[] {
  if (!Array.isArray(columns)) return properties.map((p) => ({ key: p.key }))
  const known = new Set(properties.map((p) => p.key))
  const seen = new Set<string>()
  const out: ViewColumn[] = []
  for (const entry of columns) {
    if (typeof entry !== 'object' || entry === null) continue
    const { key, width } = entry as { key?: unknown; width?: unknown }
    if (typeof key !== 'string' || key === 'title' || !known.has(key) || seen.has(key)) continue
    seen.add(key)
    out.push(
      typeof width === 'number' && Number.isFinite(width)
        ? { key, width: clampWidth(width) }
        : { key },
    )
  }
  return out
}

/**
 * SortableHeaderCell is a draggable column header (dnd-kit, like the sidebar
 * tree). The drag activates after a small pointer move so clicks still work;
 * a resize handle on the right edge reports pointer-downs to the grid.
 */
export function SortableHeaderCell({
  columnId,
  width,
  children,
  onResizeStart,
  label,
}: {
  columnId: string
  width: number
  children: ReactNode
  onResizeStart: (event: PointerEvent, key: string) => void
  /** Accessible name of the header; defaults to its text content. */
  label?: string
}) {
  const { listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id: columnId,
  })
  return (
    <th
      // Only the listeners are spread: dnd-kit's attributes would replace the
      // th's columnheader role, and header order has no keyboard support yet.
      {...listeners}
      ref={setNodeRef}
      aria-label={label}
      style={{
        width,
        minWidth: width,
        maxWidth: width,
        position: 'relative',
        transform: CSS.Transform.toString(transform),
        transition,
        opacity: isDragging ? 0.5 : undefined,
      }}
      data-testid={`column-header-${columnId}`}
      className="cursor-grab border-b border-border bg-bg-subtle px-2 py-1 text-left text-xs font-semibold text-text-muted"
    >
      {children}
      <span
        className="absolute right-0 top-0 h-full w-1.5 cursor-col-resize touch-none"
        data-testid={`column-resize-${columnId}`}
        onPointerDown={(event) => {
          event.stopPropagation()
          onResizeStart(event, columnId)
        }}
      />
    </th>
  )
}

/**
 * ColumnsMenu toggles column visibility (COL§3: hidden columns are absent
 * from the view's `columns`). The popover lists every schema property.
 */
export function ColumnsMenu({
  properties,
  visible,
  onToggle,
}: {
  properties: SchemaProperty[]
  visible: Set<string>
  onToggle: (key: string, show: boolean) => void
}) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text"
          data-testid="columns-button"
        >
          Columns
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-48 p-1">
        {properties.map((property) => (
          <label
            key={property.key}
            className="flex items-center gap-2 rounded px-2 py-1 text-sm hover:bg-bg-hover"
          >
            <input
              type="checkbox"
              data-testid={`column-toggle-${property.key}`}
              checked={visible.has(property.key)}
              onChange={() => onToggle(property.key, !visible.has(property.key))}
            />
            {property.name}
          </label>
        ))}
      </PopoverContent>
    </Popover>
  )
}
