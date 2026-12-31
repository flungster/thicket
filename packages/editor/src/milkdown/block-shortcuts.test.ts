/**
 * Block-kind shortcut tests (V1.1-T19): Mod-Alt and Mod-Shift run the matching
 * Turn into action on the caret's block (prototype §4.2); a read-only view
 * reports nothing and changes nothing; unknown combinations stay native.
 */
import { describe, it, expect } from 'vitest'
import { createMilkdown, type ThicketMilkdown } from './create'
import { editorViewCtx } from '../pm'
import type { EditorView } from '@milkdown/kit/prose/view'
import { TextSelection } from '@milkdown/kit/prose/state'

const MD = ['# Title', '', 'Body text.', ''].join('\n')

async function makeEditor(
  markdown: string,
  readOnly = false,
): Promise<{
  instance: ThicketMilkdown
  view: EditorView
}> {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance: ThicketMilkdown = await createMilkdown(root, markdown, { readOnly })
  await new Promise((resolve) => setTimeout(resolve, 0))
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view }
}

/** Presses `key` with Mod (Meta here) plus the given modifiers on the view. */
function press(view: EditorView, key: string, { alt = false, shift = false } = {}): KeyboardEvent {
  const event = new KeyboardEvent('keydown', {
    key,
    bubbles: true,
    cancelable: true,
    metaKey: true, // prosemirror-keymap's Mod is Meta on macOS and Ctrl elsewhere.
    altKey: alt,
    shiftKey: shift,
  })
  view.dom.dispatchEvent(event)
  return event
}

/** Puts the caret at the start of the given top-level block. */
function caretAt(view: EditorView, index: number) {
  const blocks: number[] = []
  let pos = 0
  view.state.doc.forEach((child) => {
    blocks.push(pos + 1) // just inside the block's start border.
    pos += child.nodeSize
  })
  view.dispatch(
    view.state.tr
      .setSelection(TextSelection.create(view.state.doc, blocks[index]))
      .scrollIntoView(),
  )
}

describe('block-kind shortcuts (V1.1-T19)', () => {
  it('turns the caret block into a heading with Mod-Alt-1', async () => {
    const { instance, view } = await makeEditor(MD)
    caretAt(view, 1) // "Body text."

    const event = press(view, '1', { alt: true })

    expect(event.defaultPrevented).toBe(true)
    const markdown = instance.getMarkdown()
    expect(markdown).toContain('# Body text.')
  })

  it('turns the caret block into a code fence with Mod-Alt-C', async () => {
    const { instance, view } = await makeEditor(MD)
    caretAt(view, 1)

    press(view, 'C', { alt: true })

    expect(instance.getMarkdown()).toContain('```')
  })

  it('turns the caret block into a quote with Mod-Shift-B', async () => {
    const { instance, view } = await makeEditor(MD)
    caretAt(view, 1)

    press(view, 'B', { shift: true })

    expect(instance.getMarkdown()).toMatch(/^> Body text\./m)
  })

  it('does not change a read-only document', async () => {
    const { instance, view } = await makeEditor(MD, true)
    caretAt(view, 1)

    press(view, '1', { alt: true })
    press(view, 'B', { shift: true })

    expect(instance.getMarkdown()).toBe(MD)
  })

  it('leaves unknown combinations to the browser', async () => {
    const { instance, view } = await makeEditor(MD)
    caretAt(view, 1)

    const event = press(view, '5', { alt: true }) // no action is bound to 5.

    expect(event.defaultPrevented).toBe(false)
    expect(instance.getMarkdown()).not.toContain('# Body')
  })
})
