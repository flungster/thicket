/**
 * Block menu reporting (FE§8.1–8.2, V1.1-T11a): the editor never draws a
 * menu. Right-click and Shift+F10 in the document report an
 * `EditorMenuRequest` for the top-level block under the pointer or caret; an
 * image or a link there takes the Block menu's place, for both triggers
 * (FE§8.2: they open the same menu). The app (`apps/web`) draws the Block
 * menu from it and runs actions through `EditorHandle.run`. A click on the
 * block handle reports the same request (see drag-handle.ts).
 *
 * The check order is image, then link, then block (R9-F07): a link gets the
 * Link menu in or out of a table, and images and links open for a read-only
 * view too — Open link and Copy link are not edit actions (FE§8.2, R9-F08).
 * The Block menu is the one that declines for tables (FE§8.3: their own
 * handles and menus, V1.1-T16) and for a read-only view; everything declines
 * without an app `onMenu`, and Shift+right-click keeps the browser's menu.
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
import { codeBlockDeclines } from './actions'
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
  /** The pointerType of the last pointerdown in this editor (R9-F09): a touch
   * long press fires contextmenu, and the browser's menu stays for text. */
  let lastPointerType: string | null = null

  /** Reports the menu a Shift+F10 opens at the caret (R9-F07, R9-F08): image
   * first, then link — both in or out of a table and for every viewer; the Block
   * menu needs edit rights and declines tables. True when a request was sent. */
  function reportShiftF10(view: EditorView, preventDefault: () => void): boolean {
    if (!onMenu) return false
    const pos = view.state.selection.$head.pos
    let coords: { left: number; top: number } | null = null
    try {
      coords = view.coordsAtPos(pos)
    } catch {
      // No layout to read (jsdom): the browser's default stays.
    }
    if (!coords) return false

    const image = imageAt(view.state, pos)
    if (image) {
      preventDefault()
      if (view.editable) coverRange(view, image.from, image.to)
      onMenu({
        kind: 'image',
        x: Math.round(coords.left),
        y: Math.round(coords.top),
        src: image.src,
      })
      return true
    }

    const link = linkAt(view.state, pos)
    if (link) {
      preventDefault()
      if (view.editable) coverRange(view, link.from, link.to)
      onMenu({
        kind: 'link',
        x: Math.round(coords.left),
        y: Math.round(coords.top),
        href: link.href,
      })
      return true
    }

    // The Block menu is for editors only, and never on a table.
    if (!view.editable) return false
    const index = blockIndexAt(view.state, view.state.selection.$anchor.pos)
    if (!blockMenuAllowed(view.state.doc.child(index))) return false
    let startCoords: { left: number; top: number } | null = null
    try {
      startCoords = view.coordsAtPos(blockStartAt(view.state, index))
    } catch {
      startCoords = null
    }
    if (!startCoords) return false
    preventDefault()
    onMenu({
      kind: 'block',
      x: Math.round(startCoords.left),
      y: Math.round(startCoords.top),
      ...(codeBlockDeclines(view.state) ? { noCodeBlock: true } : {}),
    })
    return true
  }

  return $prose(
    () =>
      new Plugin({
        key: blockMenuKey,
        view: (view) => {
          // ProseMirror runs handleKeyDown only in an editable view; viewers
          // still get the Image and Link menus with Shift+F10 (R9-F08).
          const onKeyDown = (event: KeyboardEvent) => {
            if (!onMenu || view.editable || event.key !== 'F10' || !event.shiftKey) return
            // reportShiftF10 prevents the default when it reports a menu.
            reportShiftF10(view, () => event.preventDefault())
          }
          view.dom.addEventListener('keydown', onKeyDown, true)
          // Android fires contextmenu for a long press; remember the pointer.
          const onPointerDown = (event: PointerEvent) => {
            lastPointerType = event.pointerType
          }
          view.dom.addEventListener('pointerdown', onPointerDown, true)
          return {
            destroy: () => {
              view.dom.removeEventListener('keydown', onKeyDown, true)
              view.dom.removeEventListener('pointerdown', onPointerDown, true)
            },
          }
        },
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
              // A touch long press fires this event; for text — link or block —
              // the browser's own menu stays (R9-F09). Images are unchanged.
              if (lastPointerType === 'touch') return false
              // A link gets the Link menu (FE§8.3) in or out of a table,
              // for every viewer: Open link and Copy link need no edit rights.
              const link = linkAt(view.state, hit.pos)
              if (link) {
                event.preventDefault()
                if (view.editable) coverRange(view, link.from, link.to)
                onMenu({ kind: 'link', x: event.clientX, y: event.clientY, href: link.href })
                return true
              }
              // The Block menu is for editors only, and never on a table.
              if (!view.editable) return false
              const block = topBlockAt(view.state, hit.pos)
              if (!block || !blockMenuAllowed(block.node)) return false
              event.preventDefault()
              // The action list runs on the selection: point it at the block
              // the user right-clicked, unless a selection already covers it.
              if (!selectionCovers(view, hit.pos)) selectBlockAt(view, block.index)
              onMenu({
                kind: 'block',
                x: event.clientX,
                y: event.clientY,
                ...(codeBlockDeclines(view.state) ? { noCodeBlock: true } : {}),
              })
              return true
            },
          },
          handleKeyDown: (view, event) => {
            // FE§8.2: Shift+F10 opens the menu a right-click would open at
            // the caret; images and links need no edit rights (R9-F08).
            if (!onMenu || event.key !== 'F10' || !event.shiftKey) return false
            if (view.editable) return reportShiftF10(view, () => event.preventDefault())
            // ProseMirror skips this handler in a read-only view; the plugin's
            // own listener below covers viewers with the same report.
            return false
          },
        },
      }),
  )
}
