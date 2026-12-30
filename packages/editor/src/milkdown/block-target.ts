/**
 * Top-level block targeting shared by the drag handle and the block menu
 * reporting (FE§8.1, V1.1-T11): finding the block under a position and
 * placing the selection inside a block, so an action run afterwards acts on
 * the block the user pointed at. Tables and images get no Block menu
 * (FE§8.3 — they have their own handles and menus).
 */
import type { Node as ProseNode } from '@milkdown/kit/prose/model'
import { TextSelection, type EditorState } from '@milkdown/kit/prose/state'
import type { EditorView } from '@milkdown/kit/prose/view'

/** Node types the Block menu never opens on (FE§8.3). */
export const BLOCK_MENU_EXCLUDED = new Set(['table', 'image'])

/** The index of the top-level block whose start is closest to `pos`. */
export function blockIndexAt(state: EditorState, pos: number): number {
  let acc = 0
  let best = 0
  let i = 0
  state.doc.forEach((child) => {
    if (acc <= pos) best = i
    acc += child.nodeSize
    i += 1
  })
  return Math.min(best, Math.max(0, state.doc.childCount - 1))
}

/** Start position of the top-level block at `index`. */
export function blockStartAt(state: EditorState, index: number): number {
  let pos = 0
  for (let k = 0; k < index && k < state.doc.childCount; k++) {
    pos += state.doc.child(k).nodeSize
  }
  return pos
}

/** The top-level block containing `pos`, or null for an empty document. */
export function topBlockAt(
  state: EditorState,
  pos: number,
): { index: number; start: number; node: ProseNode } | null {
  if (state.doc.childCount === 0) return null
  const index = blockIndexAt(state, pos)
  return { index, start: blockStartAt(state, index), node: state.doc.child(index) }
}

/** Whether the Block menu may open on `node` (FE§8.3). */
export function blockMenuAllowed(node: ProseNode): boolean {
  return !BLOCK_MENU_EXCLUDED.has(node.type.name)
}

/** Places the selection inside the top-level block at `index`, so a block
 * action run afterwards acts on it. Keeps the selection when the block has no
 * text position of its own. */
export function selectBlockAt(view: EditorView, index: number): void {
  const state = view.state
  if (index < 0 || index >= state.doc.childCount) return
  const start = blockStartAt(state, index)
  try {
    view.dispatch(state.tr.setSelection(TextSelection.near(state.doc.resolve(start + 1))))
  } catch {
    // No valid text position in the block; the selection stays where it is.
  }
}
