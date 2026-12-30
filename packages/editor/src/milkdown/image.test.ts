/**
 * Image menu tests (V1.1-T14): the image report on a right-click inside an
 * image (FE§8.3), including a read-only view, and the 'deleteImage' action
 * behind EditorHandle.run.
 */
import { describe, it, expect, vi } from 'vitest'
import { createMilkdown } from './create'
import { editorViewCtx } from '../pm'
import type { EditorView } from '@milkdown/kit/prose/view'
import { TextSelection } from '@milkdown/kit/prose/state'
import { imageAt } from './image'
import type { EditorMenuRequest } from '../types'

const IMG_MD = 'Before ![the pic](https://example.com/pic.png) after.\n'

async function makeEditor(
  markdown: string,
  options: {
    onMenu?: (request: EditorMenuRequest) => void
    readOnly?: boolean
  } = {},
) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown, options)
  await new Promise((resolve) => setTimeout(resolve, 0))
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view }
}

function patchHit(view: EditorView, pos: number) {
  view.posAtCoords = (() => ({ pos, side: 1, inside: true })) as unknown as typeof view.posAtCoords
}

function rightClick(view: EditorView): MouseEvent {
  const event = new MouseEvent('contextmenu', {
    bubbles: true,
    cancelable: true,
    clientX: 10,
    clientY: 20,
  })
  view.dom.dispatchEvent(event)
  return event
}

/** A position inside the first image node of the document. */
function insideFirstImage(view: EditorView): number {
  let pos = -1
  view.state.doc.descendants((node, at) => {
    if (pos === -1 && node.type.name === 'image') pos = at + 1
  })
  if (pos === -1) throw new Error('no image in the document')
  return pos
}

describe('the image report (FE§8.3 Image)', () => {
  it('a right-click inside an image reports it with its src', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(IMG_MD, { onMenu })
    try {
      const hit = insideFirstImage(view)
      const at = imageAt(view.state, hit)!
      expect(at.src).toBe('https://example.com/pic.png')
      patchHit(view, hit)
      const event = rightClick(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu).toHaveBeenCalledTimes(1)
      expect(onMenu.mock.calls[0][0]).toEqual({
        kind: 'image',
        x: 10,
        y: 20,
        src: 'https://example.com/pic.png',
      })
      // Remove image runs on the selection: it now covers the image.
      const { from, to } = view.state.selection
      expect(from).toBe(at.from)
      expect(to).toBe(at.to)
    } finally {
      await instance.destroy()
    }
  })

  it('text next to the image still reports the Block menu', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(IMG_MD, { onMenu })
    try {
      patchHit(view, 2) // "Before"
      rightClick(view)
      expect(onMenu.mock.calls[0][0].kind).toBe('block')
    } finally {
      await instance.destroy()
    }
  })

  it('a read-only view reports the image too', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(IMG_MD, { onMenu, readOnly: true })
    try {
      patchHit(view, insideFirstImage(view))
      const event = rightClick(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu.mock.calls[0][0].kind).toBe('image')
    } finally {
      await instance.destroy()
    }
  })
})

describe('the deleteImage action', () => {
  it('removes the image the selection covers', async () => {
    const { instance, view } = await makeEditor(IMG_MD)
    try {
      const at = imageAt(view.state, insideFirstImage(view))!
      view.dispatch(
        view.state.tr.setSelection(TextSelection.create(view.state.doc, at.from, at.to)),
      )
      instance.run('deleteImage')
      expect(instance.getMarkdown()).toBe('Before  after.\n')
    } finally {
      await instance.destroy()
    }
  })

  it('declines a selection without an image', async () => {
    const { instance, view } = await makeEditor('Plain words.\n')
    try {
      view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, 1, 5)))
      instance.run('deleteImage')
      expect(instance.getMarkdown()).toBe('Plain words.\n')
    } finally {
      await instance.destroy()
    }
  })
})
