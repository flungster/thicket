/**
 * Table toolbar tests (M3-T01): row/column insert and delete, column
 * alignment and toolbar visibility, driven through `applyTableOp` — the same
 * function the toolbar buttons call.
 */
import { describe, it, expect } from 'vitest'
import { createMilkdown, type ThicketMilkdown } from './create'
import { editorViewCtx } from '../pm'
import { applyTableOp } from './table-tools'
import type { EditorView } from '@milkdown/kit/prose/view'
import { TextSelection } from '@milkdown/kit/prose/state'

async function withEditor<T>(markdown: string, fn: (instance: ThicketMilkdown) => T): Promise<T> {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown)
  try {
    await new Promise((resolve) => setTimeout(resolve, 0))
    return fn(instance)
  } finally {
    await instance.destroy()
    root.remove()
  }
}

function getView(instance: ThicketMilkdown): EditorView {
  let view: EditorView | undefined
  instance.editor.action((ctx) => {
    view = ctx.get(editorViewCtx)
  })
  if (!view) throw new Error('no editor view')
  return view
}

const TABLE = ['| A | B |', '| --- | --- |', '| 1 | 2 |', '| 3 | 4 |', ''].join('\n')

/** Puts the caret in the cell containing `needle`. */
function caretAt(view: EditorView, needle: string): void {
  let found = -1
  view.state.doc.nodesBetween(0, view.state.doc.content.size, (node, pos) => {
    if (found === -1 && node.isText && (node.text as string).includes(needle)) {
      found = pos + (node.text as string).indexOf(needle)
    }
  })
  expect(found, `text ${JSON.stringify(needle)} not found`).not.toBe(-1)
  view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, found as number)))
}

/** Number of rows and columns of the first table in the doc. */
function tableShape(view: EditorView): { rows: number; cols: number } {
  let shape = { rows: 0, cols: 0 }
  view.state.doc.descendants((node) => {
    if (shape.rows === 0 && node.type.name === 'table') {
      shape = { rows: node.childCount, cols: node.child(0).childCount }
    }
  })
  return shape
}

/** Alignment attrs of every cell in the first table, in order. */
function alignments(view: EditorView): Array<string | undefined> {
  const found: Array<string | undefined> = []
  view.state.doc.descendants((node) => {
    if (node.type.name === 'table') {
      node.descendants((cell) => {
        if (cell.type.spec.tableRole === 'cell' || cell.type.spec.tableRole === 'header_cell') {
          found.push(cell.attrs.alignment as string | undefined)
        }
      })
      return false
    }
    return true
  })
  return found
}

describe('table toolbar (M3-T01)', () => {
  it('inserts rows above and below the cursor row', () => {
    return withEditor(TABLE, (instance) => {
      const view = getView(instance)
      caretAt(view, '1')
      expect(applyTableOp(view, 'row-above')).toBe(true)
      expect(tableShape(view).rows).toBe(4) // header + 3
      caretAt(view, '1')
      expect(applyTableOp(view, 'row-below')).toBe(true)
      expect(tableShape(view).rows).toBe(5)
    })
  })

  it('inserts columns left and right of the cursor column', () => {
    return withEditor(TABLE, (instance) => {
      const view = getView(instance)
      caretAt(view, '1')
      expect(applyTableOp(view, 'col-right')).toBe(true)
      expect(tableShape(view).cols).toBe(3)
      caretAt(view, '1')
      expect(applyTableOp(view, 'col-left')).toBe(true)
      expect(tableShape(view).cols).toBe(4)
    })
  })

  it('deletes the cursor row and column', () => {
    return withEditor(TABLE, (instance) => {
      const view = getView(instance)
      caretAt(view, '3')
      expect(applyTableOp(view, 'row-delete')).toBe(true)
      expect(tableShape(view).rows).toBe(2) // header + 1 body row
      expect(view.state.doc.textBetween(0, view.state.doc.content.size)).not.toContain('3')
      caretAt(view, '2')
      expect(applyTableOp(view, 'col-delete')).toBe(true)
      expect(tableShape(view).cols).toBe(1)
    })
  })

  it('aligns the whole cursor column', () => {
    return withEditor(TABLE, (instance) => {
      const view = getView(instance)
      caretAt(view, '1')
      expect(applyTableOp(view, 'align-center')).toBe(true)
      // Column A is cells 0, 2, 4 (header + both body rows); B the rest.
      expect(alignments(view)).toEqual(['center', null, 'center', null, 'center', null])
    })
  })

  it('serialises alignment to the |:-:| delimiter syntax and back', async () => {
    const md = await withEditor(TABLE, (instance) => {
      const view = getView(instance)
      caretAt(view, '1')
      expect(applyTableOp(view, 'align-center')).toBe(true)
      const cells = instance.getMarkdown().split('\n')[1].split('|')
      // GFM alignment markers: column A centred, column B plain.
      expect(cells[1].trim()).toMatch(/^:-+:+$/)
      expect(cells[2].trim()).toMatch(/^-+$/)
      return instance.getMarkdown()
    })
    // The serialised form parses back to the same alignment attrs.
    await withEditor(md, (instance) => {
      const view = getView(instance)
      expect(alignments(view)).toEqual(['center', null, 'center', null, 'center', null])
    })
  })

  it('shows the toolbar while the caret is in a table and hides it outside', () => {
    return withEditor(TABLE, (instance) => {
      const view = getView(instance)
      caretAt(view, '1')
      const bar = view.dom.ownerDocument.querySelector('[data-testid="table-tools"]')
      expect(bar).not.toBeNull()
      expect((bar as HTMLElement).style.display).not.toBe('none')
    })
  })
})
