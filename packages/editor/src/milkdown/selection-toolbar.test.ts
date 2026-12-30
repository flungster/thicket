/**
 * Selection toolbar reporting tests (V1.1-T12): a non-empty editable
 * selection reports its bounding box, a collapsed selection reports null, a
 * read-only view reports only null, and destroying the editor reports null.
 * jsdom has no layout, so `coordsAtPos` is patched.
 */
import { describe, it, expect, vi } from 'vitest'
import { createMilkdown } from './create'
import { editorViewCtx } from '../pm'
import type { EditorView } from '@milkdown/kit/prose/view'
import { TextSelection } from '@milkdown/kit/prose/state'

const MD = 'Alpha beta.\n'

async function makeEditor(
  options: { onSelectionToolbar?: (rect: DOMRect | null) => void; readOnly?: boolean } = {},
) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, MD, options)
  await new Promise((resolve) => setTimeout(resolve, 0))
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view }
}

/** jsdom has no layout: the early positions read their left edge, the later
 * ones their right edge, so a selection over "Alpha" spans x 10–44. */
function patchCoords(view: EditorView) {
  view.coordsAtPos = ((pos: number) =>
    pos < 6
      ? { left: 10, top: 20, right: 12, bottom: 32 }
      : { left: 40, top: 20, right: 44, bottom: 32 }) as unknown as typeof view.coordsAtPos
}

function select(view: EditorView, from: number, to: number) {
  view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, from, to)))
}

function lastRect(onToolbar: ReturnType<typeof vi.fn>): DOMRect | null {
  return onToolbar.mock.calls.at(-1)?.[0] ?? null
}

describe('selection toolbar reporting (V1.1-T12)', () => {
  it('a selection reports its bounding box and collapsing reports null', async () => {
    const onToolbar = vi.fn()
    const { instance, view } = await makeEditor({ onSelectionToolbar: onToolbar })
    try {
      // The initial caret reports null.
      expect(lastRect(onToolbar)).toBeNull()
      patchCoords(view)
      select(view, 1, 6) // "Alpha"
      expect(lastRect(onToolbar)).toEqual(new DOMRect(10, 20, 34, 12))
      select(view, 6, 6)
      expect(lastRect(onToolbar)).toBeNull()
    } finally {
      await instance.destroy()
    }
  })

  it('an unchanged selection reports nothing again', async () => {
    const onToolbar = vi.fn()
    const { instance, view } = await makeEditor({ onSelectionToolbar: onToolbar })
    try {
      patchCoords(view)
      select(view, 1, 6)
      const calls = onToolbar.mock.calls.length
      // The same range again reports nothing new.
      select(view, 1, 6)
      expect(onToolbar.mock.calls.length).toBe(calls)
    } finally {
      await instance.destroy()
    }
  })

  it('a read-only view reports only null', async () => {
    const onToolbar = vi.fn()
    const { instance, view } = await makeEditor({ onSelectionToolbar: onToolbar, readOnly: true })
    try {
      patchCoords(view)
      select(view, 1, 6)
      expect(onToolbar.mock.calls.length).toBeGreaterThan(0)
      for (const call of onToolbar.mock.calls) {
        expect(call[0]).toBeNull()
      }
    } finally {
      await instance.destroy()
    }
  })

  it('destroying the editor reports null', async () => {
    const onToolbar = vi.fn()
    const { instance, view } = await makeEditor({ onSelectionToolbar: onToolbar })
    patchCoords(view)
    select(view, 1, 6)
    expect(lastRect(onToolbar)).not.toBeNull()
    await instance.destroy()
    expect(lastRect(onToolbar)).toBeNull()
  })
})
