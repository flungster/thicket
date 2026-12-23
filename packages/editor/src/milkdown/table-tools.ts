/**
 * Table toolbar (M3-T01, FE§6): a floating vanilla-DOM bar with row/column
 * insert and delete plus column alignment, shown while the selection is
 * inside a table. Row and column operations apply to the row/column of the
 * cell under the cursor; alignment applies to the whole column.
 *
 * Built on prosemirror-tables primitives (re-exported by the kit) instead of
 * the Vue-based `tableBlock` component: no framework dependencies, same
 * pattern as the slash menu.
 */
import { $prose } from '@milkdown/kit/utils'
import {
  addColumnAfter,
  addColumnBefore,
  addRowAfter,
  addRowBefore,
  CellSelection,
  deleteColumn,
  deleteRow,
  findTable,
  isInTable,
  selectedRect,
  setCellAttr,
  TableMap,
} from '@milkdown/kit/prose/tables'
import type { EditorView } from '@milkdown/kit/prose/view'
import { Plugin, PluginKey, type Command } from '@milkdown/kit/prose/state'

/** Toolbar actions; row/column ops target the cursor's row/column. */
export type TableOp =
  | 'row-above'
  | 'row-below'
  | 'col-left'
  | 'col-right'
  | 'row-delete'
  | 'col-delete'
  | 'align-left'
  | 'align-center'
  | 'align-right'

const BUTTONS: Array<{ op: TableOp; label: string; title: string }> = [
  { op: 'row-above', label: '+ Row above', title: 'Insert a row above the current row' },
  { op: 'row-below', label: '+ Row below', title: 'Insert a row below the current row' },
  { op: 'col-left', label: '+ Col left', title: 'Insert a column to the left' },
  { op: 'col-right', label: '+ Col right', title: 'Insert a column to the right' },
  { op: 'row-delete', label: '− Row', title: 'Delete the current row' },
  { op: 'col-delete', label: '− Col', title: 'Delete the current column' },
  { op: 'align-left', label: 'Align left', title: 'Align the column left' },
  { op: 'align-center', label: 'Align center', title: 'Align the column center' },
  { op: 'align-right', label: 'Align right', title: 'Align the column right' },
]

/** Command-style wrappers from prosemirror-tables. */
const COMMANDS: Record<TableOp, Command> = {
  'row-above': addRowBefore,
  'row-below': addRowAfter,
  'col-left': addColumnBefore,
  'col-right': addColumnAfter,
  'row-delete': deleteRow,
  'col-delete': deleteColumn,
  'align-left': setCellAttr('alignment', 'left'),
  'align-center': setCellAttr('alignment', 'center'),
  'align-right': setCellAttr('alignment', 'right'),
}

/**
 * Runs a table operation. Alignment first selects the cursor's column so
 * `setCellAttr` reaches every cell in it; the other commands act on the
 * cursor's row/column via their own selectedRect logic. Exported for tests.
 */
export function applyTableOp(view: EditorView, op: TableOp): boolean {
  // Read view.state fresh: selectColumn dispatches before the command runs.
  if (!isInTable(view.state)) return false
  if (op.startsWith('align-')) {
    if (!selectColumn(view)) return false
  }
  const command = COMMANDS[op]
  return Boolean(
    command(view.state, (tr) => {
      view.dispatch(tr.scrollIntoView())
      return true
    }),
  )
}

/** Selects all cells of the column under the cursor. */
function selectColumn(view: EditorView): boolean {
  const state = view.state
  const found = findTable(state.selection.$head)
  if (!found) return false
  const col = selectedRect(state).left
  const table = found.node
  const map = TableMap.get(table)
  // Cell map positions are relative to the table content start.
  const lastCell = map.positionAt(map.height - 1, col, table)
  const firstCell = map.positionAt(0, col, table)
  const $last = state.doc.resolve(found.start + lastCell)
  const $first = state.doc.resolve(found.start + firstCell)
  view.dispatch(state.tr.setSelection(CellSelection.colSelection($last, $first)))
  return true
}

let toolbarEl: HTMLDivElement | undefined

/** Plugin: shows and positions the toolbar while the caret is in a table. */
export const tableTools = $prose(() => {
  return new Plugin({
    key: new PluginKey('thicketTableTools'),
    view: (view: EditorView) => {
      const update = (): void => {
        const found = findTable(view.state.selection.$head)
        const inTable = Boolean(found) && view.editable
        if (!inTable) {
          if (toolbarEl) toolbarEl.style.display = 'none'
          return
        }
        if (!toolbarEl) toolbarEl = renderToolbar(view)
        toolbarEl.style.display = 'flex'
        if (!found || !toolbarEl) return
        let coords: { left: number; top: number } | null = null
        try {
          coords = view.coordsAtPos(found.pos)
        } catch {
          // jsdom has no layout; the toolbar stays at its default position.
        }
        if (coords) {
          const hostRect = (view.dom.parentElement ?? document.body).getBoundingClientRect()
          const top = coords.top - hostRect.top - 34
          toolbarEl.style.left = `${coords.left - hostRect.left}px`
          // Never above the viewport: fall back to the table's top edge.
          toolbarEl.style.top = `${Math.max(0, top)}px`
        }
      }
      update()
      return {
        update,
        destroy: () => {
          toolbarEl?.remove()
          toolbarEl = undefined
        },
      }
    },
  })
})

function renderToolbar(view: EditorView): HTMLDivElement {
  const bar = document.createElement('div')
  bar.className = 'thicket-table-tools'
  bar.setAttribute('data-testid', 'table-tools')
  bar.style.position = 'absolute'
  bar.style.zIndex = '50'
  const host = view.dom.parentElement ?? document.body
  if (getComputedStyle(host).position === 'static') host.style.position = 'relative'
  host.appendChild(bar)
  for (const button of BUTTONS) {
    const el = document.createElement('button')
    el.type = 'button'
    el.className = 'thicket-table-tool'
    el.textContent = button.label
    el.title = button.title
    el.setAttribute('aria-label', button.title)
    // Keep the editor selection when clicking the toolbar.
    el.addEventListener('mousedown', (event) => event.preventDefault())
    el.addEventListener('click', () => applyTableOp(view, button.op))
    bar.appendChild(el)
  }
  return bar
}
