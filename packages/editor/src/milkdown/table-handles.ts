/**
 * Table row and column handles (V1.1-T16b, FE§8.3–8.4): hovering a table
 * shows a row handle at the left edge of the hovered cell and a column
 * handle above its column; a click selects that row/column and reports a
 * `table-row`/`table-col` menu request carrying the action ids that can run
 * there (`canTableOp`; the app leaves the rest out, FE§8.2). Shift+F10 with
 * the caret in a table opens the row menu at the caret. Read-only views
 * show no handles, and right-click over a table keeps the browser's menu
 * (block-menu declines tables): the handles are the way in (FE§8.3).
 *
 * One pair of elements follows the pointer, like the drag handle, instead
 * of a decoration per cell. The pointer listeners sit on the editor's host
 * so the handles survive the move from a cell onto the handle itself; jsdom
 * has no layout, so the hover and click wiring is covered by patched unit
 * tests and by e2e.
 */
import { $prose } from '@milkdown/kit/utils'
import { Plugin, PluginKey } from '@milkdown/kit/prose/state'
import type { EditorView } from '@milkdown/kit/prose/view'
import { cellAround, findTable, TableMap } from '@milkdown/kit/prose/tables'
import { TextSelection } from '@milkdown/kit/prose/state'
import type { EditorMenuRequest } from '../types'
import { canTableOp, selectColumnAt, selectRowAt, type TableOp } from './table-tools'

const tableHandlesKey = new PluginKey('thicketTableHandles')

/** The table ops of each menu, in menu order (FE§8.3); the ids match
 * `TABLE_ROW_MENU`/`TABLE_COL_MENU` in actions.ts. */
const ROW_OPS: readonly TableOp[] = [
  'row-above',
  'row-below',
  'row-move-up',
  'row-move-down',
  'row-delete',
]
const COL_OPS: readonly TableOp[] = [
  'col-left',
  'col-right',
  'col-move-left',
  'col-move-right',
  'align-left',
  'align-center',
  'align-right',
  'col-delete',
]

/** The hovered cell: the table it sits in and its row and column. */
interface TableHover {
  found: NonNullable<ReturnType<typeof findTable>>
  row: number
  col: number
}

/** The ops of a menu that can run on the current selection, as action ids. */
function availableOps(view: EditorView, ops: readonly TableOp[]): string[] {
  return ops.filter((op) => canTableOp(view, op)).map((op) => `table:${op}`)
}

/** The cell at a document position, or null when it is not in a cell. */
function cellAt(view: EditorView, pos: number): TableHover | null {
  let $pos
  try {
    $pos = view.state.doc.resolve(pos)
  } catch {
    return null
  }
  const found = findTable($pos)
  if (!found) return null
  try {
    const $cell = cellAround($pos)
    if (!$cell) return null
    const rect = TableMap.get(found.node).findCell($cell.pos - found.start)
    if (!rect) return null
    return { found, row: rect.top, col: rect.left }
  } catch {
    // findCell throws on positions that are not an exact cell start.
    return null
  }
}

export function createTableHandlesPlugin(onMenu?: (request: EditorMenuRequest) => void) {
  return $prose(() => {
    // The handles live in the plugin closure — one pair per editor, like
    // the drag handle; a module-level singleton was stolen by StrictMode.
    let rowEl: HTMLSpanElement | undefined
    let colEl: HTMLSpanElement | undefined
    let hover: TableHover | null = null

    function hide(): void {
      if (rowEl) rowEl.style.display = 'none'
      if (colEl) colEl.style.display = 'none'
      hover = null
    }

    return new Plugin({
      key: tableHandlesKey,
      view: (view) => {
        if (!onMenu) return {}
        const host = view.dom.parentElement ?? document.body
        if (!rowEl || !colEl) {
          const r = document.createElement('span')
          r.className = 'thicket-table-row-handle'
          r.textContent = '⋮⋮'
          r.title = 'Row menu'
          r.setAttribute('aria-label', 'Row menu')
          const c = document.createElement('span')
          c.className = 'thicket-table-col-handle'
          c.textContent = '⋯'
          c.title = 'Column menu'
          c.setAttribute('aria-label', 'Column menu')
          if (getComputedStyle(host).position === 'static') host.style.position = 'relative'
          host.appendChild(r)
          host.appendChild(c)
          rowEl = r
          colEl = c
        }
        const row = rowEl
        const col = colEl
        hide()

        /** Places the handles around the hovered cell: the row handle at
         * its left edge, centred on it; the column handle above the
         * column's first cell. The CSS applies the offsets. */
        function place(target: TableHover): void {
          const { found, row: r, col: c } = target
          const map = TableMap.get(found.node)
          const cellDom = view.nodeDOM(
            found.start + map.positionAt(r, c, found.node),
          ) as HTMLElement | null
          const headDom = view.nodeDOM(
            found.start + map.positionAt(0, c, found.node),
          ) as HTMLElement | null
          if (!cellDom || !headDom) return
          const hostRect = host.getBoundingClientRect()
          const cellRect = cellDom.getBoundingClientRect()
          const headRect = headDom.getBoundingClientRect()
          row.style.display = 'block'
          row.style.left = `${cellRect.left - hostRect.left}px`
          row.style.top = `${cellRect.top - hostRect.top + cellRect.height / 2}px`
          col.style.display = 'block'
          col.style.left = `${cellRect.left - hostRect.left + cellRect.width / 2}px`
          col.style.top = `${headRect.top - hostRect.top}px`
        }

        // Pointer events, not click: a touch tap may not synthesize one,
        // and touchstart is cancelled so the tap does not refocus the editor
        // and dismiss the menu it just opened (as in drag-handle.ts).
        let pressed = false
        for (const el of [row, col]) {
          el.addEventListener('touchstart', (event) => {
            event.preventDefault()
          })
          el.addEventListener('pointerdown', () => {
            pressed = true
          })
          el.addEventListener('pointercancel', () => {
            pressed = false
          })
        }
        const activate = (
          el: HTMLSpanElement,
          select: (target: TableHover) => boolean,
          kind: 'table-row' | 'table-col',
          ops: readonly TableOp[],
        ) => {
          el.addEventListener('pointerup', () => {
            if (!pressed) return
            pressed = false
            const target = hover
            if (!target) return
            // The rect and the ops read the selection before the placement
            // dispatch: the update handler clears the hover state.
            const rect = el.getBoundingClientRect()
            // The caret may sit outside the hovered table — in a paragraph or,
            // with several tables on one page, inside another (R9-F02): move it
            // into the hovered cell first, so the selection commands find this table.
            if (findTable(view.state.selection.$head)?.start !== target.found.start) {
              const map = TableMap.get(target.found.node)
              const cellPos =
                target.found.start + map.positionAt(target.row, target.col, target.found.node)
              view.dispatch(
                view.state.tr.setSelection(TextSelection.near(view.state.doc.resolve(cellPos + 1))),
              )
            }
            if (!select(target)) return
            onMenu({
              kind,
              x: Math.round(rect.left),
              y: Math.round(rect.top),
              tableOps: availableOps(view, ops),
            })
          })
        }
        activate(row, (target) => selectRowAt(view, target.row), 'table-row', ROW_OPS)
        activate(col, (target) => selectColumnAt(view, target.col), 'table-col', COL_OPS)

        // Hover follows the pointer across the whole host, so moving from a
        // cell onto a handle does not hide it; over the handles it stays.
        const onMove = (event: MouseEvent) => {
          if (!view.editable) {
            hide()
            return
          }
          if (event.target === row || event.target === col) return
          let hit: { pos: number } | null = null
          try {
            hit = view.posAtCoords({ left: event.clientX, top: event.clientY })
          } catch {
            // jsdom has no layout; the handles stay hidden there.
            return
          }
          if (!hit) {
            hide()
            return
          }
          const next = cellAt(view, hit.pos)
          if (!next) {
            hide()
            return
          }
          if (hover && hover.row === next.row && hover.col === next.col) return
          hover = next
          place(next)
        }
        host.addEventListener('mousemove', onMove)
        host.addEventListener('mouseleave', hide)

        return {
          // Stale positions after any change; the next mousemove shows them.
          update: hide,
          destroy: () => {
            host.removeEventListener('mousemove', onMove)
            host.removeEventListener('mouseleave', hide)
            row.remove()
            col.remove()
            rowEl = undefined
            colEl = undefined
          },
        }
      },
      props: {
        handleKeyDown: (view, event) => {
          // Shift+F10 in a table opens the row menu at the caret (FE§8.3;
          // block-menu declines tables, so this is the only Shift+F10).
          if (!onMenu || !view.editable || event.key !== 'F10' || !event.shiftKey) return false
          if (!cellAt(view, view.state.selection.$head.pos)) return false
          let coords: { left: number; top: number } | null = null
          try {
            coords = view.coordsAtPos(view.state.selection.$head.pos)
          } catch {
            return false
          }
          if (!coords) return false
          event.preventDefault()
          onMenu({
            kind: 'table-row',
            x: Math.round(coords.left),
            y: Math.round(coords.top),
            tableOps: availableOps(view, ROW_OPS),
          })
          return true
        },
      },
    })
  })
}
