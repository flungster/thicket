/**
 * Selection toolbar reporting (FE§8.1, §8.4, V1.1-T12): the editor never
 * draws the toolbar. Whenever the selection changes it reports the selection's
 * bounding box in viewport coordinates — a `DOMRect`, or null when the
 * selection is collapsed — and the app positions the toolbar above it. A
 * read-only view reports null and never opens one.
 */
import { $prose } from '@milkdown/kit/utils'
import { Plugin, PluginKey, type Selection } from '@milkdown/kit/prose/state'
import type { EditorView } from '@milkdown/kit/prose/view'
import type { SelectionContext } from '../types'
import { codeBlockDeclines } from './actions'

export const selectionToolbarKey = new PluginKey('thicketSelectionToolbar')

/** The bounding box of the selection, or null when it is collapsed or has no
 * coordinates (jsdom, an off-screen selection). Exported for tests. */
export function selectionToolbarRect(view: EditorView): DOMRect | null {
  const { from, to, empty } = view.state.selection
  if (empty) return null
  try {
    // The end point reads its left edge (side -1) so a one-word selection
    // spans the word, not the position past it.
    const start = view.coordsAtPos(from)
    const end = view.coordsAtPos(to, -1)
    const left = Math.min(start.left, end.left)
    const right = Math.max(start.right, end.right)
    const top = Math.min(start.top, end.top)
    const bottom = Math.max(start.bottom, end.bottom)
    return new DOMRect(left, top, right - left, bottom - top)
  } catch {
    return null
  }
}

/** True when the caret or either selection end sits inside a table cell. */
export function selectionInTable(view: EditorView): boolean {
  const state = view.state
  for (const $pos of [state.selection.$from, state.selection.$to]) {
    for (let depth = $pos.depth; depth >= 1; depth--) {
      if ($pos.node(depth).type.name === 'table') return true
    }
  }
  return false
}

export function createSelectionToolbarPlugin(
  onToolbar?: (rect: DOMRect | null, context: SelectionContext) => void,
) {
  return $prose(() => {
    /** The last reported selection: unchanged ones report nothing. */
    let lastSelection: Selection | null = null
    return new Plugin({
      key: selectionToolbarKey,
      view: (view) => {
        const report = () => {
          if (!onToolbar) return
          const selection = view.state.selection
          if (lastSelection != null && selection.eq(lastSelection)) return
          lastSelection = selection
          // The toolbar leaves out its Turn into button inside a table (R9-F03),
          // and Code block where it cannot run (Q-044).
          const inTable = view.editable && selectionInTable(view)
          onToolbar(view.editable ? selectionToolbarRect(view) : null, {
            inTable,
            ...(!inTable && codeBlockDeclines(view.state) ? { noCodeBlock: true } : {}),
          })
        }
        report()
        return {
          update: () => report(),
          destroy: () => onToolbar?.(null, { inTable: false }),
        }
      },
    })
  })
}
