/**
 * Block menu reporting tests (V1.1-T11a): right-click, Shift+F10 and a
 * handle click report a block menu request for the block under the pointer
 * or caret; Shift+right-click, tables, images, read-only views and an app
 * without `onMenu` report nothing. jsdom has no layout, so the tests patch
 * `posAtCoords`/`coordsAtPos` and drive the real ProseMirror event handlers.
 */
import { describe, it, expect, vi } from 'vitest'
import { createMilkdown, type ThicketMilkdown } from './create'
import { editorViewCtx } from '../pm'
import { blockIndexAt, blockMenuAllowed, topBlockAt } from './block-target'
import type { EditorView } from '@milkdown/kit/prose/view'
import type { EditorMenuRequest } from '../types'
import { TextSelection } from '@milkdown/kit/prose/state'

const MD = ['# Title', '', 'Body text.', '', '- one', '- two', ''].join('\n')

const TABLE_MD = ['| a | b |', '| - | - |', '| 1 | 2 |', ''].join('\n')

/** A table whose first cell holds a link (R9-F07). */
const TABLE_LINK_MD = ['| [cell](https://example.com/cell) | b |', '| - | - |'].join('\n')

const LINK_MD = ['See [the docs](https://example.com/docs) today.', ''].join('\n')

async function makeEditor(
  markdown: string,
  options: { onMenu?: (request: EditorMenuRequest) => void; readOnly?: boolean } = {},
) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance: ThicketMilkdown = await createMilkdown(root, markdown, options)
  await new Promise((resolve) => setTimeout(resolve, 0))
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view, root }
}

/** Start positions of the top-level blocks. */
function blockStarts(view: EditorView): number[] {
  const starts: number[] = []
  let pos = 0
  view.state.doc.forEach((child) => {
    starts.push(pos)
    pos += child.nodeSize
  })
  return starts
}

/** jsdom has no layout: the handler's hit test is patched to `pos`. */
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

function rightClick(view: EditorView, shiftKey = false): MouseEvent {
  const event = new MouseEvent('contextmenu', {
    bubbles: true,
    cancelable: true,
    clientX: 10,
    clientY: 20,
    shiftKey,
  })
  view.dom.dispatchEvent(event)
  return event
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
  view.dispatch(view.state.tr.setSelection(TextSelection.near(view.state.doc.resolve(pos))))
}

/** The pointerdown that precedes a long press (R9-F09). */
function pointerDown(view: EditorView, pointerType: string) {
  const event = new Event('pointerdown', { bubbles: true }) as unknown as PointerEvent
  Object.defineProperty(event, 'pointerType', { value: pointerType })
  view.dom.dispatchEvent(event)
}

describe('the block request says when Code block cannot run (Q-044)', () => {
  for (const [name, start, noCodeBlock] of [
    ['a list', '- item\n', true],
    ['a quote', '> words\n', true],
    ['a callout', '> [!NOTE]\n> words\n', true],
    ['a toggle', '<details>\n<summary>Sum</summary>\n\nwords\n\n</details>\n', true],
    ['a paragraph', 'words\n', undefined],
  ] as const) {
    it(`on ${name}`, async () => {
      const onMenu = vi.fn()
      const { instance, view } = await makeEditor(start, { onMenu })
      try {
        patchHit(view, 3)
        patchCoords(view, 5, 6)
        rightClick(view)
        shiftF10(view)
        expect(onMenu.mock.calls.map(([request]) => request.noCodeBlock)).toEqual([
          noCodeBlock,
          noCodeBlock,
        ])
      } finally {
        await instance.destroy()
      }
    })
  }
})

describe('block menu reporting (V1.1-T11a)', () => {
  it('right-click reports a block request at the pointer and selects the block', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(MD, { onMenu })
    try {
      const starts = blockStarts(view)
      expect(starts).toHaveLength(3)
      patchHit(view, starts[1] + 2)
      const event = rightClick(view)
      // Prevented: the app opens its menu from the request, not the browser's.
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu).toHaveBeenCalledTimes(1)
      expect(onMenu.mock.calls[0][0]).toEqual({ kind: 'block', x: 10, y: 20 })
      // The selection now sits in the block that was right-clicked.
      expect(topBlockAt(view.state, view.state.selection.from)?.index).toBe(1)
    } finally {
      await instance.destroy()
    }
  })

  it('Shift+right-click keeps the browser menu', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(MD, { onMenu })
    try {
      patchHit(view, blockStarts(view)[1] + 2)
      const event = rightClick(view, true)
      expect(event.defaultPrevented).toBe(false)
      expect(onMenu).not.toHaveBeenCalled()
    } finally {
      await instance.destroy()
    }
  })

  it('the Block menu does not open on a table', async () => {
    const onMenu = vi.fn()
    const table = await makeEditor(TABLE_MD, { onMenu })
    try {
      patchHit(table.view, blockStarts(table.view)[0] + 1)
      const event = rightClick(table.view)
      expect(event.defaultPrevented).toBe(false)
      expect(onMenu).not.toHaveBeenCalled()
    } finally {
      await table.instance.destroy()
    }
  })

  it('right-click on a link inside a table reports the Link menu (R9-F07)', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(TABLE_LINK_MD, { onMenu })
    try {
      let pos = -1
      view.state.doc.descendants((node, at) => {
        if (pos === -1 && node.isText && String(node.text ?? '').includes('cell')) pos = at + 1
      })
      expect(pos).toBeGreaterThan(-1)
      patchHit(view, pos)
      const event = rightClick(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu.mock.calls[0][0]).toEqual({
        kind: 'link',
        x: 10,
        y: 20,
        href: 'https://example.com/cell',
      })
    } finally {
      await instance.destroy()
    }
  })

  it('Shift+F10 on a link inside a table reports the Link menu (R9-F07)', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(TABLE_LINK_MD, { onMenu })
    try {
      let pos = -1
      view.state.doc.descendants((node, at) => {
        if (pos === -1 && node.isText && String(node.text ?? '').includes('cell')) pos = at + 1
      })
      caretAt(view, pos)
      patchCoords(view, 5, 6)
      const event = shiftF10(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu.mock.calls[0][0]).toEqual({
        kind: 'link',
        x: 5,
        y: 6,
        href: 'https://example.com/cell',
      })
    } finally {
      await instance.destroy()
    }
  })

  it('a read-only editor reports the Link menu (R9-F08)', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(LINK_MD, { onMenu, readOnly: true })
    try {
      let pos = -1
      view.state.doc.descendants((node, at) => {
        if (pos === -1 && node.isText && String(node.text ?? '').includes('docs')) pos = at + 1
      })
      patchHit(view, pos)
      const event = rightClick(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu.mock.calls[0][0]).toEqual({
        kind: 'link',
        x: 10,
        y: 20,
        href: 'https://example.com/docs',
      })
    } finally {
      await instance.destroy()
    }
  })

  it('a read-only editor reports the Image menu with Shift+F10 (R9-F08)', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(
      'Before ![the pic](https://example.com/pic.png) after.\n',
      { onMenu, readOnly: true },
    )
    try {
      let pos = -1
      view.state.doc.descendants((node, at) => {
        if (pos === -1 && node.type.name === 'image') pos = at
      })
      caretAt(view, pos)
      patchCoords(view, 5, 6)
      const event = shiftF10(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu.mock.calls[0][0]).toEqual({
        kind: 'image',
        x: 5,
        y: 6,
        src: 'https://example.com/pic.png',
      })
    } finally {
      await instance.destroy()
    }
  })

  it('a read-only editor reports nothing', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(MD, { onMenu, readOnly: true })
    try {
      patchHit(view, blockStarts(view)[1] + 2)
      const event = rightClick(view)
      expect(event.defaultPrevented).toBe(false)
      expect(onMenu).not.toHaveBeenCalled()
    } finally {
      await instance.destroy()
    }
  })

  it('a touch long press keeps the browser menu on text (R9-F09)', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(MD, { onMenu })
    try {
      pointerDown(view, 'touch') // Android fires contextmenu for a long press.
      patchHit(view, blockStarts(view)[1] + 2)
      const event = rightClick(view)
      expect(event.defaultPrevented).toBe(false)
      expect(onMenu).not.toHaveBeenCalled()
    } finally {
      await instance.destroy()
    }
  })

  it('a touch long press keeps the browser menu on a link (R9-F09)', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(LINK_MD, { onMenu })
    try {
      let pos = -1
      view.state.doc.descendants((node, at) => {
        if (pos === -1 && node.isText && String(node.text ?? '').includes('docs')) pos = at + 1
      })
      pointerDown(view, 'touch')
      patchHit(view, pos)
      const event = rightClick(view)
      expect(event.defaultPrevented).toBe(false)
      expect(onMenu).not.toHaveBeenCalled()
    } finally {
      await instance.destroy()
    }
  })

  it('a touch long press still reports the image menu (R9-F09)', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(
      'Before ![the pic](https://example.com/pic.png) after.\n',
      { onMenu },
    )
    try {
      let pos = -1
      view.state.doc.descendants((node, at) => {
        if (pos === -1 && node.type.name === 'image') pos = at + 1
      })
      pointerDown(view, 'touch') // Images are unchanged: the Image menu still opens.
      patchHit(view, pos)
      const event = rightClick(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu.mock.calls[0][0].kind).toBe('image')
    } finally {
      await instance.destroy()
    }
  })

  it('a mouse pointer reports the block menu as before (R9-F09)', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(MD, { onMenu })
    try {
      pointerDown(view, 'mouse')
      patchHit(view, blockStarts(view)[1] + 2)
      const event = rightClick(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu.mock.calls[0][0].kind).toBe('block')
    } finally {
      await instance.destroy()
    }
  })

  it('without an app callback the browser menu stays', async () => {
    const { instance, view } = await makeEditor(MD)
    try {
      patchHit(view, blockStarts(view)[1] + 2)
      const event = rightClick(view)
      expect(event.defaultPrevented).toBe(false)
    } finally {
      await instance.destroy()
    }
  })

  it('right-click inside a selection keeps the selection (FE§8.3)', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(MD, { onMenu })
    try {
      const starts = blockStarts(view)
      const from = starts[0]
      const to = starts[2]
      view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, from, to)))
      patchHit(view, starts[1] + 2)
      rightClick(view)
      expect(onMenu).toHaveBeenCalledTimes(1)
      expect(view.state.selection.from).toBe(from)
      expect(view.state.selection.to).toBe(to)
    } finally {
      await instance.destroy()
    }
  })

  it('Shift+F10 reports the block at the caret', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(MD, { onMenu })
    try {
      const starts = blockStarts(view)
      caretAt(view, starts[1] + 2)
      patchCoords(view, 5, 6)
      const event = shiftF10(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu).toHaveBeenCalledTimes(1)
      expect(onMenu.mock.calls[0][0]).toEqual({ kind: 'block', x: 5, y: 6 })
    } finally {
      await instance.destroy()
    }
  })

  it('Shift+F10 on a link reports the link menu, as a right-click does', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(
      ['See [the docs](https://example.com/docs) today.', ''].join('\n'),
      { onMenu },
    )
    try {
      // The caret inside the link text.
      let pos = -1
      view.state.doc.descendants((node, at) => {
        if (pos === -1 && node.isText && (node.text as string).includes('docs')) {
          pos = at + 1
        }
      })
      caretAt(view, pos as number)
      patchCoords(view, 5, 6)
      const event = shiftF10(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu).toHaveBeenCalledTimes(1)
      expect(onMenu.mock.calls[0][0]).toEqual({
        kind: 'link',
        x: 5,
        y: 6,
        href: 'https://example.com/docs',
      })
      // The selection now covers the link, so Edit link acts on it.
      expect(view.state.selection.empty).toBe(false)
    } finally {
      await instance.destroy()
    }
  })

  it('Shift+F10 on an image reports the image menu, as a right-click does', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(
      'Before ![the pic](https://example.com/pic.png) after.\n',
      { onMenu },
    )
    try {
      // The caret at the image's start position.
      let pos = -1
      view.state.doc.descendants((node, at) => {
        if (pos === -1 && node.type.name === 'image') pos = at
      })
      caretAt(view, pos as number)
      patchCoords(view, 5, 6)
      const event = shiftF10(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu).toHaveBeenCalledTimes(1)
      expect(onMenu.mock.calls[0][0]).toEqual({
        kind: 'image',
        x: 5,
        y: 6,
        src: 'https://example.com/pic.png',
      })
    } finally {
      await instance.destroy()
    }
  })

  it('Shift+F10 on a table opens the table row menu, not the block menu', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(TABLE_MD, { onMenu })
    try {
      // Caret inside the table's cell paragraph. The block menu declines
      // tables; the table handles plugin (V1.1-T16b) reports the row menu
      // instead (FE§8.3).
      caretAt(view, blockStarts(view)[0] + 2)
      patchCoords(view, 5, 6)
      const event = shiftF10(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu).toHaveBeenCalledTimes(1)
      expect(onMenu.mock.calls[0][0].kind).toBe('table-row')
    } finally {
      await instance.destroy()
    }
  })

  it('pressing a block handle reports the hovered block', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(MD, { onMenu })
    try {
      const starts = blockStarts(view)
      patchHit(view, starts[1] + 2)
      patchCoords(view, 30, 40)
      view.dom.dispatchEvent(
        new MouseEvent('mousemove', { bubbles: true, clientX: 30, clientY: 40 }),
      )
      const grip = view.dom.ownerDocument.querySelector('.thicket-drag-handle')
      expect(grip).not.toBeNull()
      expect((grip as HTMLElement).style.display).toBe('block')
      grip?.dispatchEvent(new MouseEvent('pointerup', { bubbles: true }))
      // Without a pointerdown first the press is not the grip's: no report.
      expect(onMenu).not.toHaveBeenCalled()
      grip?.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true }))
      grip?.dispatchEvent(new MouseEvent('pointerup', { bubbles: true }))
      expect(onMenu).toHaveBeenCalledTimes(1)
      expect(onMenu.mock.calls[0][0].kind).toBe('block')
      expect(topBlockAt(view.state, view.state.selection.from)?.index).toBe(1)
    } finally {
      await instance.destroy()
    }
  })
})

describe('block targeting helpers', () => {
  it('topBlockAt finds the top-level block around a position', async () => {
    const { instance, view } = await makeEditor(MD)
    try {
      const starts = blockStarts(view)
      expect(topBlockAt(view.state, starts[0])?.index).toBe(0)
      expect(topBlockAt(view.state, starts[1] + 3)?.index).toBe(1)
      expect(topBlockAt(view.state, view.state.doc.content.size)?.index).toBe(2)
      expect(blockIndexAt(view.state, starts[2])).toBe(2)
    } finally {
      await instance.destroy()
    }
  })

  it('an empty page still targets its single block', async () => {
    const { instance, view } = await makeEditor('')
    try {
      // ProseMirror documents always hold one block; an empty page is one
      // empty paragraph, and that is a fine Block menu target.
      expect(topBlockAt(view.state, 0)?.index).toBe(0)
    } finally {
      await instance.destroy()
    }
  })

  it('blockMenuAllowed excludes tables and images', async () => {
    const { instance, view } = await makeEditor(MD)
    try {
      for (const name of ['table', 'image'])
        expect(blockMenuAllowed({ type: { name } } as never)).toBe(false)
      expect(blockMenuAllowed(view.state.doc.child(0))).toBe(true)
    } finally {
      await instance.destroy()
    }
  })
})
