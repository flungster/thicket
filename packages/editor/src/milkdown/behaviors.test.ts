/**
 * Editor behavior verification (M3-T01, Q-014): the list input rules convert
 * `- ` / `1. ` on typing and on paste, Tab/Shift-Tab nest and unnest list
 * items, and Tab moves between table cells. These exercise the wired-up
 * editor through the same ProseMirror props real events hit.
 */
import { describe, it, expect } from 'vitest'
import { createMilkdown, type ThicketMilkdown } from './create'
import { editorViewCtx } from '../pm'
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

/** Types text through the handleTextInput prop chain, like a keyboard. */
function typeText(view: EditorView, text: string): void {
  for (const ch of text) {
    const pos = view.state.selection.from
    let handled = false
    for (const plugin of view.state.plugins) {
      const handle = plugin.props.handleTextInput
      if (!handle) continue
      // The type wants a `this` binding and a `deflt` thunk; runtime
      // handlers ignore both.
      if (handle.call(plugin, view, pos, pos, ch, () => view.state.tr)) {
        handled = true
        break
      }
    }
    if (!handled) view.dispatch(view.state.tr.insertText(ch, pos))
  }
}

/** Pastes plain text through the handlePaste prop chain, like Ctrl-V. */
function pasteText(view: EditorView, text: string): boolean {
  const event = {
    clipboardData: { getData: (type: string) => (type === 'text/plain' ? text : '') },
  }
  for (const plugin of view.state.plugins) {
    const handle = plugin.props.handlePaste
    if (handle && (handle as (v: EditorView, e: unknown) => boolean)(view, event)) return true
  }
  return false
}

/** Presses a key through the handleKeyDown prop chain, like a keyboard. */
function pressKey(view: EditorView, key: string, shift = false): boolean {
  const event = {
    key,
    shiftKey: shift,
    metaKey: false,
    ctrlKey: false,
    altKey: false,
    preventDefault: () => {},
  }
  for (const plugin of view.state.plugins) {
    const handle = plugin.props.handleKeyDown
    if (handle && (handle as (v: EditorView, e: unknown) => boolean)(view, event)) return true
  }
  return false
}

/** Puts the caret at the start of the text `needle`. */
function caretAt(view: EditorView, needle: string): EditorView {
  let found = -1
  view.state.doc.nodesBetween(0, view.state.doc.content.size, (node, pos) => {
    if (found === -1 && node.isText && (node.text as string).includes(needle)) {
      found = pos + (node.text as string).indexOf(needle)
    }
  })
  expect(found, `text ${JSON.stringify(needle)} not found`).not.toBe(-1)
  view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, found as number)))
  return view
}

function docTypes(view: EditorView): string[] {
  const types: string[] = []
  view.state.doc.forEach((node) => types.push(node.type.name))
  return types
}

describe('list input rules and nesting (M3-T01)', () => {
  it('converts a leading "- " into a bullet list while typing', () => {
    return withEditor('', (instance) => {
      const view = getView(instance)
      typeText(view, '- item')
      expect(docTypes(view)).toContain('bullet_list')
      expect(view.state.doc.textBetween(0, view.state.doc.content.size)).toContain('item')
    })
  })

  it('converts a leading "1. " into an ordered list while typing', () => {
    return withEditor('', (instance) => {
      const view = getView(instance)
      typeText(view, '1. first')
      expect(docTypes(view)).toContain('ordered_list')
      expect(view.state.doc.textBetween(0, view.state.doc.content.size)).toContain('first')
    })
  })

  it('converts pasted Markdown list text into a list', () => {
    return withEditor('', (instance) => {
      const view = getView(instance)
      expect(pasteText(view, '- a\n- b\n')).toBe(true)
      expect(docTypes(view)).toContain('bullet_list')
      const text = view.state.doc.textBetween(0, view.state.doc.content.size)
      expect(text).toContain('a')
      expect(text).toContain('b')
    })
  })

  it('nests a list item with Tab and lifts it back with Shift-Tab', () => {
    return withEditor('- top\n- second\n', (instance) => {
      const view = getView(instance)
      caretAt(view, 'second')
      expect(pressKey(view, 'Tab')).toBe(true)
      // The second item is now nested inside the first item's sublist.
      let depth2 = false
      view.state.doc.forEach((top) => {
        top.forEach((first) => {
          first.forEach((child) => {
            if (child.type.name === 'bullet_list') depth2 = true
          })
        })
      })
      expect(depth2, 'Tab should nest the item').toBe(true)

      caretAt(view, 'second')
      expect(pressKey(view, 'Tab', true)).toBe(true)
      depth2 = false
      view.state.doc.forEach((top) => {
        top.forEach((first) => {
          first.forEach((child) => {
            if (child.type.name === 'bullet_list') depth2 = true
          })
        })
      })
      expect(depth2, 'Shift-Tab should lift the item').toBe(false)
    })
  })
})

describe('table tools (M3-T01)', () => {
  const TABLE = ['| A | B |', '|:-:|--:|', '| 1 | 2 |', ''].join('\n')

  it('moves between cells with Tab', () => {
    return withEditor(TABLE, (instance) => {
      const view = getView(instance)
      caretAt(view, '1')
      const before = view.state.selection.from
      expect(pressKey(view, 'Tab')).toBe(true)
      expect(view.state.selection.from).not.toBe(before)
    })
  })

  it('moves between cells backwards with Shift-Tab', () => {
    return withEditor(TABLE, (instance) => {
      const view = getView(instance)
      caretAt(view, '1')
      pressKey(view, 'Tab') // forward to the next cell
      const forward = view.state.selection.from
      expect(pressKey(view, 'Tab', true)).toBe(true)
      expect(view.state.selection.from).not.toBe(forward)
    })
  })
})
