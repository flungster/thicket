/**
 * The `[[` autocomplete popup (M2-T08b, frontend.md §6): typing `[[` opens a
 * suggestion list backed by `onLinkSearch`; Enter inserts the chosen
 * `[[Title|id]]` wiki link. An extra "Create page '…'" item asks the app to
 * create the page first (`onCreatePage`). A plain ProseMirror plugin in the
 * style of slash.ts: arrow keys move, Enter selects, Escape closes.
 */
import { Plugin, PluginKey, TextSelection, type EditorState } from '@milkdown/kit/prose/state'
import type { Node as ProseNode } from '@milkdown/kit/prose/model'
import type { EditorView } from '@milkdown/kit/prose/view'

import type { LinkTarget, ThicketEditorProps } from '../types'
import { WIKI_NODE } from './wiki-link-node'

export interface WikiAutoOptions {
  onLinkSearch: ThicketEditorProps['onLinkSearch']
  onCreatePage?: ThicketEditorProps['onCreatePage']
}

/** One popup row: an existing page or the create-page action. */
export type WikiAutoItem = { kind: 'link'; target: LinkTarget } | { kind: 'create'; title: string }

/** Plugin state: popup visibility, current query, results, highlight. */
export interface WikiAutoState {
  open: boolean
  query: string
  /** Document position of the `[[` trigger. */
  from: number
  /** Document position the trigger text extends to (the caret when seen). */
  to: number
  selected: number
  results: LinkTarget[]
  /** Bumped on every new query; stale async results carry an old id. */
  requestId: number
}

export const wikiAutoKey = new PluginKey<WikiAutoState>('thicketWikiAuto')

const CLOSED: WikiAutoState = {
  open: false,
  query: '',
  from: 0,
  to: 0,
  selected: 0,
  results: [],
  requestId: 0,
}

/** Result meta carried on a transaction. */
type WikiAutoMeta =
  | { kind: 'close' }
  | { kind: 'select'; selected: number }
  | { kind: 'results'; id: number; query: string; results: LinkTarget[] }

/** Detects an unfinished `[[query` at the caret within a text block. */
export function detectWikiTrigger(state: EditorState): {
  query: string
  from: number
  to: number
} | null {
  const { empty } = state.selection
  if (!empty || !(state.selection instanceof TextSelection)) return null
  const $cursor = state.selection.$cursor
  if (!$cursor) return null
  const parent = $cursor.parent
  if (!parent.type.isTextblock) return null
  const before = parent.textBetween(0, $cursor.parentOffset, '\n')
  const match = /\[\[([^[\]\n]*)$/.exec(before)
  if (!match) return null
  return { query: match[1], from: $cursor.pos - match[0].length, to: $cursor.pos }
}

/** The visible rows: results first, then the create action when offered. */
export function buildWikiItems(state: WikiAutoState, canCreate: boolean): WikiAutoItem[] {
  const items: WikiAutoItem[] = state.results.map((target) => ({
    kind: 'link',
    target,
  }))
  const query = state.query.trim()
  if (
    canCreate &&
    query !== '' &&
    !state.results.some((r) => r.title.trim().toLowerCase() === query.toLowerCase())
  ) {
    items.push({ kind: 'create', title: query })
  }
  return items
}

/** Replaces the `[[query` trigger with the wiki-link node for `target`. */
export function insertWikiLink(
  view: EditorView,
  state: WikiAutoState,
  target: LinkTarget,
): boolean {
  const type = view.state.schema.nodes[WIKI_NODE]
  if (!type) return false
  const tr = view.state.tr
  tr.deleteRange(state.from, state.to)
  const node: ProseNode = type.create({
    title: target.title,
    pageId: target.id,
    target: target.title,
  })
  tr.insert(state.from, node)
  tr.setMeta(wikiAutoKey, { kind: 'close' } satisfies WikiAutoMeta)
  // Leave the caret alone if the user has typed elsewhere since.
  if (view.state.selection.from === state.to) {
    tr.setSelection(TextSelection.near(tr.doc.resolve(state.from + 1)))
  }
  view.dispatch(tr.scrollIntoView())
  return true
}

/** Position of the occurrence of `text` nearest to `near`. */
function findText(doc: ProseNode, text: string, near: number): number | null {
  let best: number | null = null
  doc.descendants((node, pos) => {
    if (!node.isTextblock) return
    // One character per inline node, so offsets match positions.
    const content = node.textBetween(0, node.content.size, undefined, '\ufffc')
    for (let i = content.indexOf(text); i >= 0; i = content.indexOf(text, i + 1)) {
      const found = pos + 1 + i
      if (best === null || Math.abs(found - near) < Math.abs(best - near)) best = found
    }
  })
  return best
}

/** Applies one popup row; the create row asks the app first (async). */
export function chooseWikiItem(
  view: EditorView,
  state: WikiAutoState,
  item: WikiAutoItem,
  options: WikiAutoOptions,
): void {
  if (item.kind === 'link') {
    insertWikiLink(view, state, item.target)
    return
  }
  if (!options.onCreatePage) return
  const trigger = view.state.doc.textBetween(state.from, state.to)
  void options.onCreatePage(item.title).then(
    (target) => {
      if (!view.dom.isConnected) return
      // Typing may have moved the trigger while the page was being created.
      const from = findText(view.state.doc, trigger, state.from)
      if (from === null) return
      insertWikiLink(view, { ...state, from, to: from + trigger.length }, target)
    },
    () => {
      // Creation failed: leave the popup open so the user can retry.
    },
  )
}

/**
 * Creates the autocomplete plugin. Results arrive asynchronously: the view
 * fires `onLinkSearch` whenever the query changes and dispatches the outcome
 * back as a meta transaction guarded by the request id.
 */
export function createWikiAutoPlugin(options: WikiAutoOptions) {
  let popupEl: HTMLDivElement | undefined
  let lastQuery: string | null = null
  let lastRequest = -1
  let destroyed = false

  return new Plugin<WikiAutoState>({
    key: wikiAutoKey,
    state: {
      init: () => CLOSED,
      apply(tr, prev, _oldState, newState) {
        const meta = tr.getMeta(wikiAutoKey) as WikiAutoMeta | undefined
        if (meta) {
          if (meta.kind === 'close') return CLOSED
          if (!prev.open) return prev
          if (meta.kind === 'select') {
            return { ...prev, selected: meta.selected }
          }
          if (meta.id !== prev.requestId || meta.query !== prev.query) return prev
          return { ...prev, results: meta.results, selected: 0 }
        }
        if (!tr.docChanged && !tr.selectionSet) return prev
        const detected = detectWikiTrigger(newState)
        if (!detected) return prev.open ? CLOSED : prev
        if (detected.query === prev.query && prev.open) {
          return { ...prev, from: detected.from, to: detected.to }
        }
        return {
          ...CLOSED,
          open: true,
          query: detected.query,
          from: detected.from,
          to: detected.to,
          requestId: prev.requestId + 1,
        }
      },
    },
    props: {
      handleKeyDown(view, event) {
        const state = wikiAutoKey.getState(view.state)
        if (!state?.open) return false
        const items = buildWikiItems(state, !!options.onCreatePage)
        if (event.key === 'Escape') {
          // Close the popup but keep what the user typed: remove
          // only the [[ trigger, leaving the query as plain text. Dropping
          // the brackets also means nothing serializes with escaped ones.
          const tr = view.state.tr.deleteRange(state.from, state.from + 2)
          tr.setMeta(wikiAutoKey, { kind: 'close' })
          view.dispatch(tr)
          return true
        }
        if (items.length === 0) return false
        if (event.key === 'ArrowDown') {
          view.dispatch(
            view.state.tr.setMeta(wikiAutoKey, {
              kind: 'select',
              selected: (state.selected + 1) % items.length,
            }),
          )
          return true
        }
        if (event.key === 'ArrowUp') {
          view.dispatch(
            view.state.tr.setMeta(wikiAutoKey, {
              kind: 'select',
              selected: (state.selected - 1 + items.length) % items.length,
            }),
          )
          return true
        }
        if (event.key === 'Enter') {
          chooseWikiItem(
            view,
            state,
            items[Math.min(state.selected, items.length - 1)] as WikiAutoItem,
            options,
          )
          return true
        }
        return false
      },
    },
    view: (view) => ({
      update: () => {
        const state = wikiAutoKey.getState(view.state)
        if (state?.open && (state.query !== lastQuery || state.requestId !== lastRequest)) {
          lastQuery = state.query
          lastRequest = state.requestId
          const id = state.requestId
          const query = state.query
          void options
            .onLinkSearch(query)
            .then((results) => {
              if (destroyed) return
              view.dispatch(
                view.state.tr.setMeta(wikiAutoKey, {
                  kind: 'results',
                  id,
                  query,
                  results,
                }),
              )
            })
            .catch(() => {})
        }
        renderPopup(view, popupEl, options, (el) => {
          popupEl = el
        })
      },
      destroy: () => {
        destroyed = true
        popupEl?.remove()
        popupEl = undefined
      },
    }),
  })
}

/** Renders (or hides) the popup under the caret, slash-menu style. */
function renderPopup(
  view: EditorView,
  popupEl: HTMLDivElement | undefined,
  options: WikiAutoOptions,
  setPopup: (el: HTMLDivElement) => void,
) {
  const state = wikiAutoKey.getState(view.state)
  if (!popupEl) {
    popupEl = document.createElement('div')
    popupEl.className = 'thicket-wiki-popup'
    popupEl.setAttribute('data-testid', 'wiki-autocomplete')
    popupEl.style.position = 'absolute'
    popupEl.style.zIndex = '50'
    const host = view.dom.parentElement ?? document.body
    if (getComputedStyle(host).position === 'static') host.style.position = 'relative'
    host.appendChild(popupEl)
    setPopup(popupEl)
  }
  if (!state?.open) {
    popupEl.style.display = 'none'
    return
  }
  const items = buildWikiItems(state, !!options.onCreatePage)
  popupEl.style.display = 'block'
  popupEl.innerHTML = ''
  items.forEach((item, index) => {
    const row = document.createElement('div')
    row.className = 'thicket-wiki-item'
    row.dataset.selected = String(index === state.selected)
    if (item.kind === 'create') {
      row.textContent = `Create page “${item.title}”`
    } else {
      row.textContent = item.target.title
      if (item.target.spaceName) {
        const where = document.createElement('span')
        where.className = 'thicket-wiki-space'
        where.textContent = item.target.spaceName
        row.appendChild(where)
      }
    }
    row.onmousedown = (event) => {
      event.preventDefault()
      chooseWikiItem(view, { ...state, selected: index }, item, options)
    }
    popupEl?.appendChild(row)
  })
  if (items.length === 0) {
    const empty = document.createElement('div')
    empty.className = 'thicket-wiki-empty'
    empty.textContent = 'No matches'
    popupEl.appendChild(empty)
  }
  let coords: { left: number; bottom: number } | null = null
  try {
    coords = view.coordsAtPos(Math.min(state.from, view.state.doc.content.size), 1)
  } catch {
    // jsdom has no layout; the popup stays at its default position.
  }
  if (coords) {
    const hostRect = (view.dom.parentElement ?? document.body).getBoundingClientRect()
    popupEl.style.left = `${coords.left - hostRect.left}px`
    popupEl.style.top = `${coords.bottom - hostRect.top + 4}px`
  }
}
