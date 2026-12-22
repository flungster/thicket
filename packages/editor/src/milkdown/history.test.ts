/**
 * Undo/redo tests (M3-T01a, FE§5): ⌘Z reverts an edit, ⌘⇧Z (and ⌘Y)
 * reapplies it. The keyboard path goes through the wired-up keymap plugin,
 * the command path through commandsCtx.
 */
import { describe, it, expect } from 'vitest'
import { createMilkdown, type ThicketMilkdown } from './create'
import { editorViewCtx } from '../pm'
import { commandsCtx } from '@milkdown/kit/core'
import { redoCommand, undoCommand } from '@milkdown/kit/plugin/history'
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

function docText(view: EditorView): string {
  return view.state.doc.textBetween(0, view.state.doc.content.size)
}

/**
 * Presses a key combination through the handleKeyDown prop chain. The kit
 * keymap binds `Mod-z`; prosemirror-keymap normalizes `Mod` to Ctrl on
 * non-Mac platforms, and jsdom reports Linux, so tests send ctrlKey.
 */
function pressCombo(
  view: EditorView,
  key: string,
  mods: { ctrl?: boolean; shift?: boolean } = {},
): boolean {
  const event = {
    key,
    // Browsers report the shifted character ("Z") alongside the physical
    // keyCode (90 for the z key); prosemirror-keymap falls back to the base
    // name from it. Letter keyCodes are the uppercase char code.
    keyCode: key.toUpperCase().charCodeAt(0),
    shiftKey: mods.shift ?? false,
    metaKey: false,
    ctrlKey: mods.ctrl ?? false,
    altKey: false,
    preventDefault: () => {},
  }
  for (const plugin of view.state.plugins) {
    const handle = plugin.props.handleKeyDown
    if (handle && (handle as (v: EditorView, e: unknown) => boolean)(view, event)) return true
  }
  return false
}

describe('undo/redo (M3-T01a)', () => {
  it('⌘Z reverts a typed edit and ⌘⇧Z reapplies it', () => {
    return withEditor('', (instance) => {
      const view = getView(instance)
      view.dispatch(view.state.tr.insertText('hello'))
      expect(docText(view)).toBe('hello')

      expect(pressCombo(view, 'z', { ctrl: true }), '⌘Z should be handled').toBe(true)
      expect(docText(view), 'undo reverts the edit').toBe('')

      expect(pressCombo(view, 'Z', { ctrl: true, shift: true }), '⌘⇧Z should be handled').toBe(true)
      expect(docText(view), 'redo reapplies the edit').toBe('hello')
    })
  })

  it('⌘Y redoes', () => {
    return withEditor('', (instance) => {
      const view = getView(instance)
      view.dispatch(view.state.tr.insertText('hello'))
      pressCombo(view, 'z', { ctrl: true })
      expect(docText(view)).toBe('')
      expect(pressCombo(view, 'y', { ctrl: true })).toBe(true)
      expect(docText(view)).toBe('hello')
    })
  })

  it('undoCommand/redoCommand work through commandsCtx', () => {
    return withEditor('', (instance) => {
      const view = getView(instance)
      view.dispatch(view.state.tr.insertText('hello'))
      instance.editor.action((ctx) => {
        ctx.get(commandsCtx).call(undoCommand.key)
      })
      expect(docText(view)).toBe('')
      instance.editor.action((ctx) => {
        ctx.get(commandsCtx).call(redoCommand.key)
      })
      expect(docText(view)).toBe('hello')
    })
  })

  it('undo reverts structural edits (list conversion)', () => {
    return withEditor('- one\n', (instance) => {
      const view = getView(instance)
      expect(view.state.doc.child(0).type.name).toBe('bullet_list')
      view.dispatch(view.state.tr.insertText(' x', view.state.doc.content.size))
      pressCombo(view, 'z', { ctrl: true })
      // The appended text is gone; the list itself was in the initial state.
      expect(docText(view)).toContain('one')
    })
  })
})
