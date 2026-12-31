/**
 * Table operations (M3-T01, FE§8.4): row/column insert, delete, move and
 * column alignment, built on prosemirror-tables primitives (re-exported by
 * the kit) and a couple of swap commands of our own for moves. Row and
 * column ops apply to the row/column of the selection; alignment applies to
 * the whole column.
 *
 * The header row cannot be moved or deleted (FE§8.4); the ops decline and
 * the menus leave those items out (FE§8.2). The floating toolbar that used
 * to drive these ops is gone: V1.1-T16b puts handles and menus over the
 * table instead.
 */
import { Fragment, type Node as ProseNode } from '@milkdown/kit/prose/model'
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
import { TextSelection, type Command } from '@milkdown/kit/prose/state'

/** Table actions; row/column ops target the selection's row/column. */
export type TableOp =
  | 'row-above'
  | 'row-below'
  | 'col-left'
  | 'col-right'
  | 'row-move-up'
  | 'row-move-down'
  | 'col-move-left'
  | 'col-move-right'
  | 'row-delete'
  | 'col-delete'
  | 'align-left'
  | 'align-center'
  | 'align-right'

/** Command-style wrappers from prosemirror-tables. */
const COMMANDS: Partial<Record<TableOp, Command>> = {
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

export interface TableInfo {
  /** The table's row under the selection; the header row is 0. */
  rowIndex: number
  rowCount: number
  /** The table's column under the selection. */
  colIndex: number
  colCount: number
  /** True when the selection sits in the header row (row 0). */
  header: boolean
}

/** Where the selection sits in its table, or null outside one. The row and
 * column handles report this with their menu requests (FE§8.2, §8.3). The
 * counts come from the table itself: `selectedRect` only covers the cells
 * the selection touches. */
export function tableInfo(view: EditorView): TableInfo | null {
  const found = findTable(view.state.selection.$head)
  if (!found) return null
  const table = found.node
  const rect = selectedRect(view.state)
  let colCount = 0
  table.forEach((row) => {
    colCount = Math.max(colCount, row.childCount)
  })
  return {
    rowIndex: rect.top,
    rowCount: table.childCount,
    colIndex: rect.left,
    colCount,
    header: rect.top === 0,
  }
}

/** Whether an op can run right now; the menus omit what declines (FE§8.2).
 * The header row is never moved, deleted, or inserted above — a GFM table
 * starts with its header — and moves stop at the table edges. */
export function canTableOp(view: EditorView, op: TableOp): boolean {
  const info = tableInfo(view)
  if (!info) return false
  switch (op) {
    case 'row-above':
      // Inserting above row 0 would land outside the table: the insert
      // wraps in a second table and the original stays (observed). GFM has
      // no row above the header either way.
      return !info.header
    case 'row-move-up':
      // Row 0 is the header and never moves; row 1 sits under it.
      return info.rowIndex >= 2
    case 'row-move-down':
      return !info.header && info.rowIndex < info.rowCount - 1
    case 'row-delete':
      // The header row stays; so does the last body row (a table keeps one).
      return !info.header && info.rowCount > 1
    case 'col-delete':
      return info.colCount > 1
    case 'col-move-left':
      return info.colIndex >= 1
    case 'col-move-right':
      return info.colIndex < info.colCount - 1
    default:
      return true
  }
}

/**
 * Runs a table operation. Alignment first selects the cursor's column so
 * `setCellAttr` reaches every cell in it; the other commands act on the
 * selection's row/column via their own logic. Exported for tests.
 */
export function applyTableOp(view: EditorView, op: TableOp): boolean {
  // Read view.state fresh: selectColumn dispatches before the command runs.
  if (!isInTable(view.state)) return false
  if (!canTableOp(view, op)) return false
  if (op.startsWith('align-')) {
    if (!selectColumn(view)) return false
  }
  const command = COMMANDS[op]
  if (command) {
    return Boolean(
      command(view.state, (tr) => {
        view.dispatch(tr.scrollIntoView())
        return true
      }),
    )
  }
  if (op === 'row-move-up') return moveRow(view, -1)
  if (op === 'row-move-down') return moveRow(view, 1)
  if (op === 'col-move-left') return moveColumn(view, -1)
  return moveColumn(view, 1)
}

/** Selects all cells of the column under the cursor. */
function selectColumn(view: EditorView): boolean {
  const found = findTable(view.state.selection.$head)
  if (!found) return false
  return selectColumnAt(view, selectedRect(view.state).left)
}

/** Selects all cells of the table's column `col`. Exported for the
 * column handle (V1.1-T16b). */
export function selectColumnAt(view: EditorView, col: number): boolean {
  const found = findTable(view.state.selection.$head)
  if (!found) return false
  const table = found.node
  const map = TableMap.get(table)
  // Cell map positions are relative to the table content start.
  const lastCell = map.positionAt(map.height - 1, col, table)
  const firstCell = map.positionAt(0, col, table)
  const $last = view.state.doc.resolve(found.start + lastCell)
  const $first = view.state.doc.resolve(found.start + firstCell)
  view.dispatch(view.state.tr.setSelection(CellSelection.colSelection($last, $first)))
  return true
}

/** Row start positions and sizes inside the table, in child order.
 * `tableStart` is `findTable().start`: the position of the table's first
 * row, i.e. just past the table's open token. */
function rowLayout(table: ProseNode, tableStart: number) {
  const layout: Array<{ start: number; size: number }> = []
  let pos = tableStart
  table.forEach((child) => {
    layout.push({ start: pos, size: child.nodeSize })
    pos += child.nodeSize
  })
  return layout
}

/** Puts the caret at the start of the row's first cell. */
function selectRow(view: EditorView, rowStart: number): void {
  // Row start + 2: past the row and cell open tokens, at the first cell's
  // paragraph. A plain caret keeps later ops on this row (selectedRect
  // walks up from it); a CellSelection is not needed.
  view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, rowStart + 2)))
}

/** Places the caret in the table's row `row` (0 is the header). Exported
 * for the row handle (V1.1-T16b). */
export function selectRowAt(view: EditorView, row: number): boolean {
  const found = findTable(view.state.selection.$head)
  if (!found) return false
  const layout = rowLayout(found.node, found.start)
  const entry = layout[row]
  if (!entry) return false
  selectRow(view, entry.start)
  return true
}

/** Swaps the selection's row with its neighbour (dir −1 up, +1 down) and
 * selects the moved row. The header row never moves. */
function moveRow(view: EditorView, dir: -1 | 1): boolean {
  const found = findTable(view.state.selection.$head)
  if (!found) return false
  const table = found.node
  const layout = rowLayout(table, found.start)
  const from = selectedRect(view.state).top
  const to = from + dir
  if (to < 0 || to >= layout.length) return false
  const a = table.child(from)
  const b = table.child(to)
  const start = Math.min(layout[from].start, layout[to].start)
  const end = Math.max(layout[from].start + layout[from].size, layout[to].start + layout[to].size)
  // The two rows land on the slots they already occupied; the span keeps
  // its total size, so no other row moves. The moved row (a) takes slot
  // `to`: first when moving up, second when moving down.
  const swapped = dir === 1 ? Fragment.from([b, a]) : Fragment.from([a, b])
  view.dispatch(view.state.tr.replaceWith(start, end, swapped).scrollIntoView())
  selectRow(view, dir === 1 ? start + b.nodeSize : start)
  return true
}

/** Swaps the selection's column with its neighbour (dir −1 left, +1 right)
 * in every row, alignment attributes and all, then selects the moved column. */
function moveColumn(view: EditorView, dir: -1 | 1): boolean {
  const found = findTable(view.state.selection.$head)
  if (!found) return false
  const table = found.node
  const col = selectedRect(view.state).left
  const neighbour = col + dir
  const colCount = table.child(0).childCount
  if (neighbour < 0 || neighbour >= colCount) return false
  let tr = view.state.tr
  // found.start is the table's content start: where row 0 begins.
  let rowStart = found.start
  table.forEach((row) => {
    // The same cells reordered: the row keeps its size, so later rows stay
    // where they were.
    const cells = []
    for (let i = 0; i < row.childCount; i++) cells.push(row.child(i))
    const swap = [...cells]
    ;[swap[col], swap[neighbour]] = [swap[neighbour], swap[col]]
    tr = tr.replaceWith(rowStart + 1, rowStart + row.nodeSize - 1, Fragment.from(swap))
    rowStart += row.nodeSize
  })
  view.dispatch(tr.scrollIntoView())
  return selectColumnAt(view, neighbour)
}
