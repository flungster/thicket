/**
 * The block-kind shortcuts (V1.1-T19, prototype §4.2): they run the matching
 * Turn into action on the caret's block through `runEditorAction`, so the menu,
 * the toolbar and the keys all reach one command list. The combinations are:
 * Text `Mod-Alt-0`, Heading 1–3 `Mod-Alt-1..3`, Numbered list `Mod-Alt-7`,
 * Bulleted list `Mod-Alt-8`, Code block `Mod-Alt-C` and Quote `Mod-Shift-B`.
 * Read-only views decline everything; unknown combinations stay native.
 */
import { Plugin } from '@milkdown/kit/prose/state'
import { runEditorAction } from './actions'

/** Mod+Alt, no Shift: digit or letter key to block action id. */
const ALT_KEYS: Record<string, string> = {
  '0': 'text',
  '1': 'heading1',
  '2': 'heading2',
  '3': 'heading3',
  // Numbered list is Mod-Alt-7; bulleted is Mod-Alt-8 (prototype §4.2).
  '7': 'orderedList',
  '8': 'bulletList',
  c: 'codeBlock',
}

/** Mod+Shift, no Alt. */
const SHIFT_KEYS: Record<string, string> = { b: 'quote' }

/** Creates the ProseMirror plugin for the block-kind shortcuts; wire it up in
 * `create.ts` with `$prose(createBlockShortcutPlugin)`. */
export function createBlockShortcutPlugin() {
  return new Plugin({
    props: {
      handleKeyDown(view, event) {
        // Mod is Meta on macOS and Ctrl elsewhere (prosemirror-keymap rule).
        if (!view.editable || !(event.metaKey || event.ctrlKey)) return false
        const key = event.key.toLowerCase()
        if (event.altKey && !event.shiftKey) {
          const id = ALT_KEYS[key]
          if (!id) return false
          event.preventDefault()
          runEditorAction(view, id)
          return true
        }
        if (!event.altKey && event.shiftKey) {
          const id = SHIFT_KEYS[key]
          if (!id) return false
          event.preventDefault()
          runEditorAction(view, id)
          return true
        }
        return false
      },
    },
  })
}
