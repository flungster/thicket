/**
 * Block menu reporting (FE§8.1–8.2, V1.1-T11a): the editor never draws a
 * menu. Right-click and Shift+F10 in the document report an
 * `EditorMenuRequest` for the top-level block under the pointer or caret; an
 * image or a link there takes the Block menu's place, for both triggers
 * (FE§8.2: they open the same menu). The app (`apps/web`) draws the Block
 * menu from it and runs actions through `EditorHandle.run`. A click on the
 * block handle reports the same request (see drag-handle.ts).
 *
 * Declines — leaving the browser's menu in place — for Shift+right-click
 * (FE§8.2), tables (FE§8.3: their own handles and menus, V1.1-T16), a
 * read-only view, and an app without `onMenu`. Images report an Image-menu
 * request instead (FE§8.3, V1.1-T14) and also open for a read-only view.
 * An accepted right-click is prevented: the app opens its menu from the
 * request instead. The app's menu trigger never wraps the editor, so a long
 * press on editor text stays native (FE§8.2).
 */
import { $prose } from '@milkdown/kit/utils'
import { Plugin, PluginKey, TextSelection } from '@milkdown/kit/prose/state'
import type { EditorView } from '@milkdown/kit/prose/view'
import type { EditorMenuRequest } from '../types'
import {
  blockIndexAt,
  blockMenuAllowed,
  blockStartAt,
  selectBlockAt,
  topBlockAt,
} from './block-target'
import { imageAt } from './image'
import { linkAt } from './link'

export const blockMenuKey = new PluginKey('thicketBlockMenu')

/** The selection already covers `pos`, so a block action still applies to the
 * whole selection (FE§8.3). */
function selectionCovers(view: EditorView, pos: number): boolean {
  const { from, to } = view.state.selection
  return pos >= from && pos <= to
}

/** Points the selection at `[from, to)` unless it already covers it, so the
 * action a menu runs lands on the right-clicked or caret-targeted node. */
function coverRange(view: EditorView, from: number, to: number): void {
  const { from: selFrom, to: selTo } = view.state.selection
  if (selFrom <= from && selTo >= to) return
  view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, from, to)))
}

export function createBlockMenuPlugin(onMenu?: (request: EditorMenuRequest) => void) {
  return $prose(
    () =>
      new Plugin({
        key: blockMenuKey,
        props: {
          handleDOMEvents: {
            contextmenu: (view, event) => {
              if (!onMenu || event.shiftKey) return false
              let hit: { pos: number } | null = null
              try {
                hit = view.posAtCoords({ left: event.clientX, top: event.clientY })
              } catch {
                // No layout to hit-test (jsdom); the browser's menu stays.
                return false
              }
              if (!hit) return false
              // An image gets the Image menu (FE§8.3), viewable and editable
              // alike; the app leaves Remove image out without edit rights.
              const image = imageAt(view.state, hit.pos)
              if (image) {
                event.preventDefault()
                if (view.editable) coverRange(view, image.from, image.to)
                onMenu({ kind: 'image', x: event.clientX, y: event.clientY, src: image.src })
                return true
              }
              if (!view.editable) return false
              const block = topBlockAt(view.state, hit.pos)
              if (!block || !blockMenuAllowed(block.node)) return false
              // A link gets the Link menu (FE§8.3), not the Block menu.
              const link = linkAt(view.state, hit.pos)
              event.preventDefault()
              if (link) {
                coverRange(view, link.from, link.to)
                onMenu({
                  kind: 'link',
                  x: event.clientX,
                  y: event.clientY,
                  href: link.href,
                })
                return true
              }
              // The action list runs on the selection: point it at the block
              // the user right-clicked, unless a selection already covers it.
              if (!selectionCovers(view, hit.pos)) selectBlockAt(view, block.index)
              onMenu({ kind: 'block', x: event.clientX, y: event.clientY })
              return true
            },
          },
          handleKeyDown: (view, event) => {
            if (!onMenu || !view.editable || event.key !== 'F10' || !event.shiftKey) return false
            const pos = view.state.selection.$head.pos
            const coordsAt = (at: number) => {
              try {
                return view.coordsAtPos(at)
              } catch {
                return null
              }
            }
            // FE§8.2: Shift+F10 opens the menu a right-click opens at the
            // caret — an image or a link takes the Block menu's place, in
            // the same order as the contextmenu handler above.
            const image = imageAt(view.state, pos)
            if (image) {
              const coords = coordsAt(pos)
              if (!coords) return false
              event.preventDefault()
              coverRange(view, image.from, image.to)
              onMenu({
                kind: 'image',
                x: Math.round(coords.left),
                y: Math.round(coords.top),
                src: image.src,
              })
              return true
            }
            const index = blockIndexAt(view.state, view.state.selection.$anchor.pos)
            const node = view.state.doc.child(index)
            if (!blockMenuAllowed(node)) return false
            const link = linkAt(view.state, pos)
            if (link) {
              const coords = coordsAt(pos)
              if (!coords) return false
              event.preventDefault()
              coverRange(view, link.from, link.to)
              onMenu({
                kind: 'link',
                x: Math.round(coords.left),
                y: Math.round(coords.top),
                href: link.href,
              })
              return true
            }
            const start = blockStartAt(view.state, index)
            const coords = coordsAt(start)
            if (!coords) return false
            event.preventDefault()
            onMenu({
              kind: 'block',
              x: Math.round(coords.left),
              y: Math.round(coords.top),
            })
            return true
          },
        },
      }),
  )
}
