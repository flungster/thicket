/**
 * Paste over selection (FE§8.4, V1.1-T13a): pasting one `http:`, `https:`
 * or `mailto:` URL over a non-empty selection links the selected text with
 * that URL — the text stays, only the mark goes on. Any other paste content
 * is left to the editor's normal paste. The address rule of link.ts decides
 * what counts as one URL.
 */
import { $prose } from '@milkdown/kit/utils'
import { Plugin, PluginKey } from '@milkdown/kit/prose/state'
import type { EditorView } from '@milkdown/kit/prose/view'
import { isSingleUrl } from './link'

export const linkPasteKey = new PluginKey('thicketLinkPaste')

/** Applies the paste rule; true when it handled the paste. Exported for
 * tests: the clipboard event itself is not synthesizable in jsdom. */
export function applyLinkPaste(view: EditorView, pasted: string): boolean {
  const { empty, from, to } = view.state.selection
  if (empty || !isSingleUrl(pasted)) return false
  const linkType = view.state.schema.marks.link
  if (!linkType) return false
  view.dispatch(
    view.state.tr.addMark(from, to, linkType.create({ href: pasted.trim() })).scrollIntoView(),
  )
  return true
}

function clipboardText(event: Event): string {
  const data = (event as ClipboardEvent).clipboardData
  if (!data) return ''
  return data.getData('text/plain') || data.getData('text') || ''
}

/**
 * The plugin returns `undefined`, never `false`, for a paste it does not
 * handle: `someProp` stops at the first non-undefined result, so a `false`
 * here — or anywhere earlier — would end the chain for every later plugin.
 * Registered before Milkdown's upload plugin, whose own `handlePaste`
 * returns `false` for text pastes and would otherwise block this one.
 */
export function createLinkPastePlugin() {
  return $prose(
    () =>
      new Plugin({
        key: linkPasteKey,
        props: {
          handlePaste: (view, event) => {
            const pasted = clipboardText(event)
            if (!isSingleUrl(pasted)) return undefined
            return applyLinkPaste(view, pasted) || undefined
          },
        },
      }),
  )
}
