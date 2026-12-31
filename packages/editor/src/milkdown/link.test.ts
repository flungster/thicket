/**
 * Link tests (V1.1-T13a): the address rule (FE§8.4) including the odd
 * casings and padding the done-when names; the setLink/unsetLink actions
 * behind EditorHandle.run; the Link menu report on a right-click inside a
 * link; and the paste-over-selection rule.
 */
import { describe, it, expect, vi } from 'vitest'
import { createMilkdown } from './create'
import { editorViewCtx } from '../pm'
import type { EditorView } from '@milkdown/kit/prose/view'
import { TextSelection } from '@milkdown/kit/prose/state'
import { isSingleUrl, linkAt, normalizeLinkAddress } from './link'
import { applyLinkPaste } from './link-paste'
import type { EditorMenuRequest } from '../types'

describe('the link address rule (FE§8.4)', () => {
  it('allows http, https and mailto, unchanged', () => {
    expect(normalizeLinkAddress('https://example.com')).toBe('https://example.com')
    expect(normalizeLinkAddress('http://example.com/a?b=c')).toBe('http://example.com/a?b=c')
    expect(normalizeLinkAddress('mailto:ann@example.com')).toBe('mailto:ann@example.com')
  })

  it('allows relative paths and prefixes a schemeless address', () => {
    expect(normalizeLinkAddress('/spaces/ann')).toBe('/spaces/ann')
    expect(normalizeLinkAddress('example.com')).toBe('https://example.com')
    expect(normalizeLinkAddress(' www.example.com ')).toBe('https://www.example.com')
  })

  it('rejects every other scheme, whatever its casing or padding', () => {
    expect(normalizeLinkAddress('javascript:alert(1)')).toBeNull()
    expect(normalizeLinkAddress('JaVaScRiPt:alert(1)')).toBeNull()
    expect(normalizeLinkAddress('  javascript:alert(1)  ')).toBeNull()
    expect(normalizeLinkAddress('data:text/html,hi')).toBeNull()
    expect(normalizeLinkAddress('ftp://example.com')).toBeNull()
    expect(normalizeLinkAddress('')).toBeNull()
    expect(normalizeLinkAddress('   ')).toBeNull()
  })

  it('recognises one URL for the paste rule', () => {
    expect(isSingleUrl('https://example.com')).toBe(true)
    expect(isSingleUrl(' mailto:a@b.c ')).toBe(true)
    expect(isSingleUrl('https://a.example https://b.example')).toBe(false)
    expect(isSingleUrl('look https://example.com')).toBe(false)
    expect(isSingleUrl('/relative')).toBe(false)
  })
})

const LINK_MD = 'See [the docs](https://example.com/docs) now.\n'

async function makeEditor(
  markdown: string,
  options: { onMenu?: (request: EditorMenuRequest) => void } = {},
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

describe('the link actions (FE§8.3 Link, §8.4)', () => {
  it('setLink links the selection and replaces an existing href', async () => {
    const { instance, view } = await makeEditor('Link this.\n')
    try {
      view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, 6, 10))) // "this"
      instance.run('setLink', 'https://example.com')
      expect(instance.getMarkdown()).toContain('[this](https://example.com)')
      // Editing the link swaps the href, it does not nest a second one.
      instance.run('setLink', 'https://elsewhere.example')
      expect(instance.getMarkdown()).toContain('[this](https://elsewhere.example)')
      expect(instance.getMarkdown().split('elsewhere.example').length - 1).toBe(1)
    } finally {
      await instance.destroy()
    }
  })

  it('setLink declines a collapsed selection and a rejected address', async () => {
    const { instance, view } = await makeEditor('Plain.\n')
    try {
      view.dispatch(view.state.tr.setSelection(TextSelection.near(view.state.doc.resolve(1))))
      instance.run('setLink', 'https://example.com')
      expect(instance.getMarkdown()).not.toContain('example.com')
      view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, 1, 6)))
      instance.run('setLink', 'javascript:alert(1)')
      expect(instance.getMarkdown()).not.toContain('javascript')
      // A schemeless address survives the rule as https://.
      instance.run('setLink', 'example.com')
      expect(instance.getMarkdown()).toContain('[Plain](https://example.com)')
    } finally {
      await instance.destroy()
    }
  })

  it('unsetLink removes the mark and declines a selection without one', async () => {
    const { instance, view } = await makeEditor(LINK_MD)
    try {
      const range = linkAt(view.state, 6)!
      view.dispatch(
        view.state.tr.setSelection(TextSelection.create(view.state.doc, range.from, range.to)),
      )
      instance.run('unsetLink')
      expect(instance.getMarkdown()).toBe('See the docs now.\n')
      instance.run('unsetLink')
      // Second run: no link left to take off.
      expect(instance.getMarkdown()).toBe('See the docs now.\n')
    } finally {
      await instance.destroy()
    }
  })
})

describe('the Link menu report (FE§8.3 Link)', () => {
  it('a right-click inside a link reports it with its href and selects it', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(LINK_MD, { onMenu })
    try {
      // Position inside the link text ("the docs").
      patchHit(view, 6)
      const event = rightClick(view)
      expect(event.defaultPrevented).toBe(true)
      expect(onMenu).toHaveBeenCalledTimes(1)
      expect(onMenu.mock.calls[0][0]).toEqual({
        kind: 'link',
        x: 10,
        y: 20,
        href: 'https://example.com/docs',
      })
      // The link actions apply to the selection: it now covers the link.
      const range = linkAt(view.state, 6)!
      const { from, to } = view.state.selection
      expect(from).toBe(range.from)
      expect(to).toBe(range.to)
    } finally {
      await instance.destroy()
    }
  })

  it('a right-click on a selection over the link keeps the selection', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(LINK_MD, { onMenu })
    try {
      const range = linkAt(view.state, 6)!
      view.dispatch(
        view.state.tr.setSelection(
          TextSelection.create(view.state.doc, range.from - 1, range.to + 1),
        ),
      )
      patchHit(view, 6)
      rightClick(view)
      expect(onMenu.mock.calls[0][0].kind).toBe('link')
      const { from, to } = view.state.selection
      expect(from).toBe(range.from - 1)
      expect(to).toBe(range.to + 1)
    } finally {
      await instance.destroy()
    }
  })

  it('text without a link still reports the Block menu', async () => {
    const onMenu = vi.fn()
    const { instance, view } = await makeEditor(LINK_MD, { onMenu })
    try {
      patchHit(view, 2) // "See", outside the link
      rightClick(view)
      expect(onMenu.mock.calls[0][0].kind).toBe('block')
    } finally {
      await instance.destroy()
    }
  })
})

describe('the paste-over-selection rule (FE§8.4)', () => {
  it('one URL over a selection links the text', async () => {
    const { instance, view } = await makeEditor('Keep this text.\n')
    try {
      view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, 6, 10))) // "this"
      expect(applyLinkPaste(view, 'https://example.com')).toBe(true)
      expect(instance.getMarkdown()).toContain('[this](https://example.com) text.')
    } finally {
      await instance.destroy()
    }
  })

  it('other paste content leaves the editor alone', async () => {
    const { instance, view } = await makeEditor('Keep this text.\n')
    try {
      view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, 5, 9)))
      expect(applyLinkPaste(view, 'just words')).toBe(false)
      expect(applyLinkPaste(view, 'https://a.example https://b.example')).toBe(false)
      expect(applyLinkPaste(view, 'javascript:x')).toBe(false)
      expect(instance.getMarkdown()).toBe('Keep this text.\n')
      // A collapsed selection is a normal paste.
      view.dispatch(view.state.tr.setSelection(TextSelection.near(view.state.doc.resolve(1))))
      expect(applyLinkPaste(view, 'https://example.com')).toBe(false)
    } finally {
      await instance.destroy()
    }
  })
})

describe('linkAtSelection (R9-F16)', () => {
  it('returns the href of a link at the caret', async () => {
    const { instance, view } = await makeEditor(LINK_MD)
    try {
      let pos = -1
      view.state.doc.descendants((node, at) => {
        if (pos === -1 && node.isText && String(node.text ?? '').includes('docs')) pos = at + 1
      })
      view.dispatch(view.state.tr.setSelection(TextSelection.near(view.state.doc.resolve(pos))))
      expect(instance.linkAtSelection()).toBe('https://example.com/docs')
    } finally {
      await instance.destroy()
    }
  })

  it('returns null when the caret is outside every link', async () => {
    const { instance, view } = await makeEditor(LINK_MD)
    try {
      // The caret sits in "See", before the link.
      view.dispatch(view.state.tr.setSelection(TextSelection.near(view.state.doc.resolve(1))))
      expect(instance.linkAtSelection()).toBeNull()
    } finally {
      await instance.destroy()
    }
  })
})
