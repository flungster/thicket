/**
 * Image targeting (FE§8.3 Image, V1.1-T14): finding the image node under a
 * position and deleting the image a selection covers. Images get their own
 * menu (Open image, Download image, Copy link — Remove image), never the
 * Block menu; the report carries the src and the app draws the menu.
 */
import type { Node as ProseNode } from '@milkdown/kit/prose/model'
import type { EditorState } from '@milkdown/kit/prose/state'
import type { EditorView } from '@milkdown/kit/prose/view'

/** The nearest textblock ancestor of `pos`, or null. */
function textBlockAt(state: EditorState, pos: number): { node: ProseNode; start: number } | null {
  const $pos = state.doc.resolve(pos)
  for (let depth = $pos.depth; depth >= 1; depth--) {
    const node = $pos.node(depth)
    if (node.isTextblock) return { node, start: $pos.start(depth) }
  }
  return null
}

/** The image node around `pos` and its src. Exported for tests. */
export function imageAt(
  state: EditorState,
  pos: number,
): { from: number; to: number; src: string } | null {
  const imageType = state.schema.nodes.image
  if (!imageType) return null
  const block = textBlockAt(state, pos)
  if (!block) return null
  let at = block.start
  let found: { from: number; to: number; src: string } | null = null
  block.node.forEach((child) => {
    const end = at + child.nodeSize
    if (!found && child.type === imageType && at <= pos && pos <= end) {
      found = { from: at, to: end, src: String(child.attrs.src ?? '') }
    }
    at = end
  })
  return found
}

/**
 * Removes the image the selection covers (Remove image, FE§8.3). Declines on
 * a collapsed selection or one that covers no image.
 */
export function deleteImage(view: EditorView): boolean {
  const imageType = view.state.schema.nodes.image
  if (!imageType) return false
  const { from, to, empty } = view.state.selection
  if (empty) return false
  const holder: { range: { from: number; to: number } | null } = { range: null }
  view.state.doc.descendants((node, pos) => {
    if (holder.range) return false
    if (node.type !== imageType) return
    const start = pos
    const end = pos + node.nodeSize
    if (start < to && end > from) holder.range = { from: start, to: end }
  })
  if (!holder.range) return false
  const range = holder.range
  view.dispatch(view.state.tr.delete(range.from, range.to).scrollIntoView())
  return true
}
