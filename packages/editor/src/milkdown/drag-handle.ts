/**
 * Block drag handles (M3-T01): hovering a top-level block shows a grip at
 * its left edge; dragging the grip onto another block reorders them. One
 * grip element follows the hovered block instead of a widget decoration per
 * block — decorations on every block made large documents (the 500 KB
 * corpus file) seconds slower to render. Clicking the grip opens the app's
 * Block menu on the hovered block (FE§8.3 Block), reported through
 * `onBlockMenu` when the app provided one (V1.1-T11a).
 *
 * Reordering is `moveBlockToIndex`, a pure document operation exported for
 * tests. The hover and DnD wiring needs real layout, so jsdom covers the
 * command and the grip element; e2e covers the interaction.
 */
import { $prose } from '@milkdown/kit/utils'
import { Plugin, PluginKey, type Transaction } from '@milkdown/kit/prose/state'
import type { EditorState } from '@milkdown/kit/prose/state'
import type { EditorMenuRequest } from '../types'
import { codeBlockDeclines } from './actions'
import { blockIndexAt, blockStartAt, selectBlockAt } from './block-target'

const dragHandleKey = new PluginKey('thicketDragHandle')

/** How long the grip stays after the pointer leaves the editor. */
const HIDE_DELAY_MS = 400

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

// The block indexing helpers live in block-target.ts, shared with the block
// menu reporting and the action list.

/**
 * The grip and drag state live in the plugin closure — one grip per editor.
 * A module-level singleton was stolen by the second editor of a StrictMode
 * remount and removed when the stale first instance was destroyed, which
 * left the page without a grip at all.
 */
export function createDragHandlePlugin(onBlockMenu?: (request: EditorMenuRequest) => void) {
  return $prose(() => {
    let gripEl: HTMLSpanElement | undefined
    let draggingIndex: number | null = null
    let hoverIndex = -1
    let hideTimer: ReturnType<typeof setTimeout> | undefined

    function keepGrip(): void {
      clearTimeout(hideTimer)
    }

    function hideGrip(): void {
      keepGrip()
      if (gripEl) gripEl.style.display = 'none'
      hoverIndex = -1
    }

    /** The grip sits outside the editor, so the pointer leaves the editor on
     * its way there: give it time to arrive (R9-F48). */
    function hideGripSoon(): void {
      keepGrip()
      hideTimer = setTimeout(hideGrip, HIDE_DELAY_MS)
    }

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
        grip.addEventListener('mouseenter', keepGrip)
        grip.addEventListener('mouseleave', hideGripSoon)
        if (onBlockMenu) {
          // A tap or click on the grip opens the Block menu on the hovered
          // block. Pointer events, not click: a touch tap may not synthesize
          // one, and a drag must not open the menu (its pointer stream ends
          // in pointercancel, and a drag ends without pointerup).
          let pressed = false
          grip.addEventListener('touchstart', (event) => {
            // Cancelling touchstart stops the compat mouse/focus chain the
            // browser runs for a tap; its touchend focus restore would
            // dismiss the menu the tap just opened. (HTML5 drag from touch
            // does not exist, so dragging is not affected.)
            event.preventDefault()
          })
          grip.addEventListener('pointerdown', () => {
            pressed = true
          })
          grip.addEventListener('pointercancel', () => {
            pressed = false
          })
          grip.addEventListener('pointerup', () => {
            if (!pressed) return
            pressed = false
            const index = hoverIndex
            if (index < 0) return
            const rect = grip.getBoundingClientRect()
            selectBlockAt(view, index)
            onBlockMenu({
              kind: 'block',
              x: Math.round(rect.left),
              y: Math.round(rect.top),
              ...(codeBlockDeclines(view.state) ? { noCodeBlock: true } : {}),
            })
          })
        }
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
            keepGrip()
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
            keepGrip()
            const index = blockIndexAt(view.state, hit.pos)
            if (index === hoverIndex) return false
            let coords: { left: number; top: number } | null = null
            try {
              coords = view.coordsAtPos(blockStartAt(view.state, index))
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
            hideGripSoon()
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
}
