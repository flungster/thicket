/**
 * Table handle tests (V1.1-T16b): hovering a table shows the row and
 * column handles, a handle click selects its row/column and reports a
 * table-row/table-col request carrying the ops that can run; Shift+F10 in a
 * table opens the row menu at the caret. Read-only views and an app without
 * `onMenu` show nothing. jsdom has no layout, so the tests patch
 * `posAtCoords`/`coordsAtPos` and dispatch the real events on the host.
 */
import { describe, it, expect, vi } from 'vitest'
import { createMilkdown, type ThicketMilkdown } from './create'
import { editorViewCtx } from '../pm'
import { findTable, TableMap, CellSelection } from '@milkdown/kit/prose/tables'
import { tableInfo } from './table-tools'
import type { EditorView } from '@milkdown/kit/prose/view'
import type { EditorMenuRequest } from '../types'
import { TextSelection } from '@milkdown/kit/prose/state'

const MD = ['| a | b |', '| - | - |', '| 1 | 2 |', '', 'After.', ''].join('\n')

const TWO_TABLES_MD = [
  '| a | b |',
  '| - | - |',
  '| 1 | 2 |',
  '',
  'Between.',
  '',
  '| c | d |',
  '| - | - |',
  '| 3 | 4 |',
  '',
].join('\n')

async function makeEditor(
  options: { onMenu?: (request: EditorMenuRequest) => void; readOnly?: boolean } = {},
  md: string = MD,
) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance: ThicketMilkdown = await createMilkdown(root, md, options)
  await new Promise((resolve) => setTimeout(resolve, 0))
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view, root }
}

/** The tables of the document in order. */
function docTables(view: EditorView): NonNullable<ReturnType<typeof findTable>>[] {
  const founds: NonNullable<ReturnType<typeof findTable>>[] = []
  view.state.doc.forEach((node, offset) => {
    if (node.type.name === 'table') founds.push(findTable(view.state.doc.resolve(offset + 1))!)
  })
  return founds
}

/** A position inside the paragraph of cell (row, col) of `table`. */
function posIn(table: NonNullable<ReturnType<typeof findTable>>, row: number, col: number): number {
  return table.start + TableMap.get(table.node).positionAt(row, col, table.node) + 1
}

/** A position inside the paragraph of the cell at (row, col). */
function cellContentPos(view: EditorView, row: number, col: number): number {
  const found = findTable(view.state.doc.resolve(1))
  if (!found) throw new Error('no table')
  return found.start + TableMap.get(found.node).positionAt(row, col, found.node) + 1
}

function patchHit(view: EditorView, pos: number) {
  view.posAtCoords = (() => ({ pos, side: 1, inside: true })) as unknown as typeof view.posAtCoords
}

function patchCoords(view: EditorView, left: number, top: number) {
  view.coordsAtPos = (() => ({
    left,
    top,
    right: left,
    bottom: top,
  })) as unknown as typeof view.coordsAtPos
}

function hover(view: EditorView, target?: EventTarget) {
  const event = new MouseEvent('mousemove', {
    bubbles: true,
    cancelable: true,
    clientX: 5,
    clientY: 6,
  })
  ;(target ?? view.dom).dispatchEvent(event)
}

function press(el: HTMLElement): void {
  el.dispatchEvent(new Event('pointerdown', { bubbles: true }))
  el.dispatchEvent(new Event('pointerup', { bubbles: true }))
}

function handles(view: EditorView): HTMLElement[] {
  return Array.from(
    view.dom.ownerDocument.querySelectorAll('.thicket-table-row-handle, .thicket-table-col-handle'),
  ) as HTMLElement[]
}

function handle(view: EditorView, className: string): HTMLElement {
  const el = view.dom.ownerDocument.querySelector<HTMLElement>(`.thicket-${className}`)
  if (!el) throw new Error(`no .thicket-${className}`)
  return el
}

function shiftF10(view: EditorView): KeyboardEvent {
  const event = new KeyboardEvent('keydown', {
    key: 'F10',
    shiftKey: true,
    bubbles: true,
    cancelable: true,
  })
  view.dom.dispatchEvent(event)
  return event
}

function caretAt(view: EditorView, pos: number) {
  view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, pos)))
}

describe('table handles (V1.1-T16b)', () => {
  it('renders one pair of handles, hidden until the pointer hovers a table', async () => {
    const { instance, view } = await makeEditor({ onMenu: vi.fn() })
    try {
      const all = handles(view)
      expect(all).toHaveLength(2)
      expect(all.every((el) => el.style.display === 'none')).toBe(true)
      patchHit(view, cellContentPos(view, 0, 0))
      hover(view)
      expect(handle(view, 'table-row-handle').style.display).toBe('block')
      expect(handle(view, 'table-col-handle').style.display).toBe('block')
      // Outside the table the handles hide again.
      const after = view.state.doc.content.size - 1
      patchHit(view, after)
      hover(view)
      expect(handle(view, 'table-row-handle').style.display).toBe('none')
    } finally {
      await instance.destroy()
    }
  })

  it('no handles without onMenu', async () => {
    const { instance, view } = await makeEditor()
    try {
      expect(handles(view)).toHaveLength(0)
    } finally {
      await instance.destroy()
    }
  })

  it('a read-only view shows no handles and no Shift+F10 menu', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor({ onMenu, readOnly: true })
    try {
      patchHit(view, cellContentPos(view, 0, 0))
      hover(view)
      const all = handles(view)
      expect(all.length).toBeGreaterThan(0)
      expect(all.every((el) => el.style.display === 'none')).toBe(true)
      caretAt(view, cellContentPos(view, 0, 0))
      const event = shiftF10(view)
      expect(event.defaultPrevented).toBe(false)
      expect(onMenu).not.toHaveBeenCalled()
    } finally {
      await instance.destroy()
    }
  })

  it('clicking the row handle selects the row and reports the ops that can run', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor({ onMenu })
    try {
      patchHit(view, cellContentPos(view, 1, 0)) // body row
      hover(view)
      const rowHandle = handle(view, 'table-row-handle')
      press(rowHandle)
      expect(onMenu).toHaveBeenCalledTimes(1)
      const request = onMenu.mock.calls[0][0] as EditorMenuRequest
      expect(request.kind).toBe('table-row')
      // Body row of a two-row table: no move (header stays put, no row
      // below), insert and delete left in (FE§8.2 omission).
      expect(request.tableOps).toEqual(['table:row-above', 'table:row-below', 'table:row-delete'])
      // The selection moved into the hovered row.
      expect(tableInfo(view)?.rowIndex).toBe(1)
    } finally {
      await instance.destroy()
    }
  })

  it('the row handle works with the caret outside the table', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor({ onMenu })
    try {
      // The caret in the paragraph after the table: the handle click must
      // move it into the hovered cell before selecting the row (observed in
      // e2e: a page whose first block is text left the click inert).
      const after = view.state.doc.content.size - 2 // inside the trailing 'After.' paragraph
      caretAt(view, after)
      patchHit(view, cellContentPos(view, 1, 0)) // body row
      hover(view)
      press(handle(view, 'table-row-handle'))
      expect(onMenu).toHaveBeenCalledTimes(1)
      const request = onMenu.mock.calls[0][0] as EditorMenuRequest
      expect(request.kind).toBe('table-row')
      expect(tableInfo(view)?.rowIndex).toBe(1)
    } finally {
      await instance.destroy()
    }
  })

  it('the row handle acts on the hovered table, not the caret’s', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor({ onMenu }, TWO_TABLES_MD)
    try {
      const [first, second] = docTables(view)
      // The caret sits in the first table; the pointer hovers a body row of
      // the second one (R9-F02: it must not act on table 1).
      caretAt(view, posIn(first, 1, 0))
      patchHit(view, posIn(second, 1, 0))
      hover(view)
      press(handle(view, 'table-row-handle'))
      expect(onMenu).toHaveBeenCalledTimes(1)
      const request = onMenu.mock.calls[0][0] as EditorMenuRequest
      expect(request.kind).toBe('table-row')
      // The selection moved into the hovered table’s row.
      expect(findTable(view.state.selection.$head)?.start).toBe(second.start)
      expect(tableInfo(view)?.rowIndex).toBe(1)
    } finally {
      await instance.destroy()
    }
  })

  it('the column handle acts on the hovered table, not the caret’s', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor({ onMenu }, TWO_TABLES_MD)
    try {
      const [first, second] = docTables(view)
      caretAt(view, posIn(first, 1, 0))
      patchHit(view, posIn(second, 1, 0))
      hover(view)
      press(handle(view, 'table-col-handle'))
      expect(onMenu).toHaveBeenCalledTimes(1)
      const request = onMenu.mock.calls[0][0] as EditorMenuRequest
      expect(request.kind).toBe('table-col')
      // The column selection sits in the hovered table.
      expect(view.state.selection).toBeInstanceOf(CellSelection)
      expect(findTable(view.state.selection.$head)?.start).toBe(second.start)
      expect(tableInfo(view)?.colIndex).toBe(0)
    } finally {
      await instance.destroy()
    }
  })

  it('clicking the column handle selects the column and reports its ops', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor({ onMenu })
    try {
      patchHit(view, cellContentPos(view, 1, 0))
      hover(view)
      press(handle(view, 'table-col-handle'))
      expect(onMenu).toHaveBeenCalledTimes(1)
      const request = onMenu.mock.calls[0][0] as EditorMenuRequest
      expect(request.kind).toBe('table-col')
      // Column 0 of two: no left move, the rest left in (insert stays —
      // a column can be added on either side).
      expect(request.tableOps).toEqual([
        'table:col-left',
        'table:col-right',
        'table:col-move-right',
        'table:align-left',
        'table:align-center',
        'table:align-right',
        'table:col-delete',
      ])
      expect(view.state.selection).toBeInstanceOf(CellSelection)
      expect(tableInfo(view)?.colIndex).toBe(0)
    } finally {
      await instance.destroy()
    }
  })

  it('the handles stay under the pointer when it moves onto them', async () => {
    const { instance, view } = await makeEditor({ onMenu: vi.fn() })
    try {
      patchHit(view, cellContentPos(view, 0, 0))
      hover(view)
      const rowHandle = handle(view, 'table-row-handle')
      hover(view, rowHandle)
      expect(rowHandle.style.display).toBe('block')
    } finally {
      await instance.destroy()
    }
  })

  it('Shift+F10 in a table opens the row menu with the header ops omitted', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor({ onMenu })
    try {
      caretAt(view, cellContentPos(view, 0, 0)) // header row
      patchCoords(view, 5, 6)
      const event = shiftF10(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu).toHaveBeenCalledTimes(1)
      expect(onMenu.mock.calls[0][0]).toEqual({
        kind: 'table-row',
        x: 5,
        y: 6,
        // The header row cannot be inserted above, moved or deleted.
        tableOps: ['table:row-below'],
      })
    } finally {
      await instance.destroy()
    }
  })

  it('Shift+F10 outside a table reports nothing', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor({ onMenu })
    try {
      const after = view.state.doc.content.size - 1
      caretAt(view, after)
      // No layout to place a menu at: neither the block menu (which
      // declines the coordinates) nor the table handles report anything.
      view.coordsAtPos = (() => null) as unknown as typeof view.coordsAtPos
      const event = shiftF10(view)
      expect(event.defaultPrevented).toBe(false)
      expect(onMenu).not.toHaveBeenCalled()
    } finally {
      await instance.destroy()
    }
  })
})
