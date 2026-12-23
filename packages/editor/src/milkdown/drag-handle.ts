/**
 * Block drag handles (M3-T01): hovering a top-level block shows a grip at
 * its left edge; dragging the grip onto another block reorders them. One
 * grip element follows the hovered block instead of a widget decoration per
 * block — decorations on every block made large documents (the 500 KB
 * corpus file) seconds slower to render.
 *
 * Reordering is `moveBlockToIndex`, a pure document operation exported for
 * tests. The hover and DnD wiring needs real layout, so jsdom covers the
 * command and the grip element; e2e covers the interaction.
 */
import { $prose } from '@milkdown/kit/utils'
import { Plugin, PluginKey, type Transaction } from '@milkdown/kit/prose/state'
import type { EditorState } from '@milkdown/kit/prose/state'

const dragHandleKey = new PluginKey('thicketDragHandle')

/** Singleton grip and drag state, like the slash menu's menuEl. */
let gripEl: HTMLSpanElement | undefined
let draggingIndex: number | null = null
let hoverIndex = -1

/**
 * Builds the transaction that moves the top-level block at `fromIndex` so it
 * ends up at `toIndex` (final position in the reordered document). Returns
 * null for no-ops and out-of-range indices; the caller dispatches. Exported
 * for tests.
 */
export function moveBlockToIndex(
  state: EditorState,
  fromIndex: number,
  toIndex: number,
): Transaction | null {
  const doc = state.doc
  if (fromIndex < 0 || fromIndex >= doc.childCount) return null
  const target = Math.max(0, Math.min(toIndex, doc.childCount - 1))
  if (target === fromIndex) return null

  const node = doc.child(fromIndex)
  let fromPos = 0
  for (let k = 0; k < fromIndex; k++) fromPos += doc.child(k).nodeSize

  const tr = state.tr
  tr.delete(fromPos, fromPos + node.nodeSize)
  const after = tr.doc
  if (target >= after.childCount) {
    tr.insert(after.content.size, node)
  } else {
    let pos = 0
    for (let k = 0; k < target; k++) pos += after.child(k).nodeSize
    tr.insert(pos, node)
  }
  return tr
}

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
function blockStart(state: EditorState, index: number): number {
  let pos = 0
  for (let k = 0; k < index && k < state.doc.childCount; k++) {
    pos += state.doc.child(k).nodeSize
  }
  return pos
}

function hideGrip(): void {
  if (gripEl) gripEl.style.display = 'none'
  hoverIndex = -1
}

/** Plugin: the hover grip plus HTML5 drag-and-drop reordering. */
export const dragHandles = $prose(() => {
  return new Plugin({
    key: dragHandleKey,
    view: (view) => {
      if (!gripEl) {
        gripEl = document.createElement('span')
        gripEl.className = 'thicket-drag-handle'
        gripEl.textContent = '⋮⋮'
        gripEl.draggable = true
        gripEl.title = 'Drag to move'
        gripEl.setAttribute('aria-label', 'Drag to move block')
        const host = view.dom.parentElement ?? document.body
        if (getComputedStyle(host).position === 'static') host.style.position = 'relative'
        host.appendChild(gripEl)
      }
      const grip = gripEl
      grip.addEventListener('dragstart', (event) => {
        draggingIndex = hoverIndex
        event.dataTransfer?.setData('text/plain', String(hoverIndex))
        if (event.dataTransfer) event.dataTransfer.effectAllowed = 'move'
      })
      grip.addEventListener('dragend', () => {
        // Clears a cancelled drag too (Escape, drop outside): without this
        // the grip would never reappear and dragover would stay captured.
        draggingIndex = null
        hideGrip()
      })
      hideGrip()
      return {
        // Stale positions after any change; the next mousemove shows it again.
        update: hideGrip,
        destroy: () => {
          grip.remove()
          gripEl = undefined
        },
      }
    },
    props: {
      handleDOMEvents: {
        mousemove: (view, event) => {
          if (!gripEl || draggingIndex !== null || !view.editable) return false
          let hit: { pos: number } | null = null
          try {
            hit = view.posAtCoords({ left: event.clientX, top: event.clientY })
          } catch {
            // jsdom has no layout; the grip stays hidden there.
            return false
          }
          if (!hit) return false
          const index = blockIndexAt(view.state, hit.pos)
          if (index === hoverIndex) return false
          let coords: { left: number; top: number } | null = null
          try {
            coords = view.coordsAtPos(blockStart(view.state, index))
          } catch {
            return false
          }
          if (!coords) return false
          const hostRect = (view.dom.parentElement ?? document.body).getBoundingClientRect()
          gripEl.style.display = 'block'
          gripEl.style.left = `${coords.left - hostRect.left - 26}px`
          gripEl.style.top = `${coords.top - hostRect.top}px`
          hoverIndex = index
          return false
        },
        mouseleave: () => {
          hideGrip()
          return false
        },
        // No dragover handler: ProseMirror core registers dragover/dragenter
        // on editable views and preventDefaults them (prosemirror-view's
        // editHandlers), so the browser fires drop over the editor without
        // one here.
        drop: (view, event) => {
          if (draggingIndex === null) return false
          const from = draggingIndex
          draggingIndex = null
          let pos: number | null = null
          try {
            pos = view.posAtCoords({ left: event.clientX, top: event.clientY })?.pos ?? null
          } catch {
            return false
          }
          if (pos === null) return false
          const tr = moveBlockToIndex(view.state, from, blockIndexAt(view.state, pos))
          if (!tr) return false
          view.dispatch(tr.scrollIntoView())
          event.preventDefault()
          hideGrip()
          return true
        },
      },
    },
  })
})
