/**
 * Block drag handle tests (M3-T01): `moveBlockToIndex` reorders top-level
 * blocks, and every top-level block gets a grip widget. The HTML5 DnD wiring
 * itself needs real layout and is covered by e2e, not here.
 */
import { describe, it, expect } from 'vitest'
import { createMilkdown, type ThicketMilkdown } from './create'
import { editorViewCtx } from '../pm'
import { blockIndexAt } from './block-target'
import { moveBlockToIndex } from './drag-handle'
import type { EditorView } from '@milkdown/kit/prose/view'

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

const DOC = ['# One', '', 'Para two.', '', '## Three', ''].join('\n')

function blockTexts(view: EditorView): string[] {
  const texts: string[] = []
  view.state.doc.forEach((node) => {
    texts.push(node.textBetween(0, node.content.size, '\n'))
  })
  return texts
}

describe('moveBlockToIndex (M3-T01)', () => {
  it('moves a block down past its neighbours', () => {
    return withEditor(DOC, (instance) => {
      const view = getView(instance)
      const tr = moveBlockToIndex(view.state, 0, 2)
      expect(tr).not.toBeNull()
      view.dispatch(tr!)
      expect(blockTexts(view)).toEqual(['Para two.', 'Three', 'One'])
    })
  })

  it('moves a block up', () => {
    return withEditor(DOC, (instance) => {
      const view = getView(instance)
      const tr = moveBlockToIndex(view.state, 2, 0)
      expect(tr).not.toBeNull()
      view.dispatch(tr!)
      expect(blockTexts(view)).toEqual(['Three', 'One', 'Para two.'])
    })
  })

  it('rejects no-ops and out-of-range indices', () => {
    return withEditor(DOC, (instance) => {
      const view = getView(instance)
      expect(moveBlockToIndex(view.state, 1, 1)).toBeNull()
      expect(moveBlockToIndex(view.state, 99, 0)).toBeNull()
      expect(moveBlockToIndex(view.state, -1, 0)).toBeNull()
    })
  })

  it('treats an index past the end as the last position', () => {
    return withEditor(DOC, (instance) => {
      const view = getView(instance)
      const tr = moveBlockToIndex(view.state, 0, 99)
      expect(tr).not.toBeNull()
      view.dispatch(tr!)
      expect(blockTexts(view)).toEqual(['Para two.', 'Three', 'One'])
    })
  })

  it('blockIndexAt maps positions to the nearest top-level block', () => {
    return withEditor(DOC, (instance) => {
      const view = getView(instance)
      expect(blockIndexAt(view.state, 0)).toBe(0)
      // Position inside the second block resolves to index 1.
      const secondStart = view.state.doc.child(0).nodeSize
      expect(blockIndexAt(view.state, secondStart + 1)).toBe(1)
      expect(blockIndexAt(view.state, view.state.doc.content.size)).toBe(2)
    })
  })

  it('renders one hover grip, hidden until the pointer moves', () => {
    return withEditor(DOC, (instance) => {
      const view = getView(instance)
      // A single grip element follows the hovered block; jsdom has no
      // layout, so posAtCoords throws there and the grip stays hidden.
      const grips = view.dom.ownerDocument.querySelectorAll('.thicket-drag-handle')
      expect(grips.length).toBe(1)
      const grip = grips[0] as HTMLElement
      expect(grip.draggable).toBe(true)
      expect(grip.style.display).toBe('none')
    })
  })
})
