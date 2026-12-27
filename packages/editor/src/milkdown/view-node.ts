/**
 * The `thicket_view` block node (M5-T08a, specs/markdown.md §3.5): a
 * ```thicket-view fence carrying `collection:` and `view:` keys. Other
 * renderers see the fence as code; the editor renders it as a live view
 * through the app-provided `renderCollectionView`.
 *
 * The node view is an empty container: the app renders the live view into
 * it through a React portal (Editor.tsx), so the embed keeps the app's React
 * context (query client, router). Without a mount callback — the harness,
 * read-only contexts — the node shows the fence it stands for, so the block
 * is never blank.
 *
 * The fence is a standard mdast `code` node, but Milkdown's parser takes the
 * first matching rule, so a remark plugin rewrites it to a private mdast
 * type before commonmark's code-block rule sees it (like callout and
 * toggle); toMarkdown re-emits the same fence, byte-identical for the corpus
 * shapes (roundtrip).
 */
import { $nodeSchema, $remark, $view } from '@milkdown/kit/utils'
import type { MarkdownNode } from '@milkdown/kit/transformer'
import type { Node as ProseNode } from '@milkdown/kit/prose/model'
import type { EditorView } from '@milkdown/kit/prose/view'

/** ProseMirror node type name. */
export const VIEW_NODE = 'thicket_view'
/** The fence's info string; exactly this, nothing else (MD§3.5). */
const FENCE_LANG = 'thicket-view'
/** Custom mdast node type name used between the document and remark: the
 * parser takes the first matching rule, so the fence is rewritten to its own
 * type before commonmark's code-block rule sees it (like callout and toggle). */
const VIEW_MD = 'thicketView'

/** Called when a view node's container mounts or unmounts (Editor.tsx). */
export type EmbedMount = (container: HTMLElement, collectionId: string, viewId: string) => void
export type EmbedUnmount = (container: HTMLElement) => void

/** A mounted embed the app portal-renders into (Editor.tsx). */
export interface EmbedHost {
  /** Unique per mount, for the portal key. */
  id: number
  container: HTMLElement
  collectionId: string
  viewId: string
}

/** One `key: value` line of the fence body. */
function attrLines(value: string): Record<string, string> {
  const attrs: Record<string, string> = {}
  for (const line of value.split('\n')) {
    const match = /^(collection|view):\s*(.*)$/.exec(line.trim())
    if (match) attrs[match[1]] = match[2] ?? ''
  }
  return attrs
}

/** The fence body for two keys, in the corpus's order. */
function fenceBody(collection: string, view: string): string {
  return `collection: ${collection}\nview: ${view}`
}

/** The fence text for a node's ids; the no-app-renderer fallback. */
export function viewFenceText(collection: string, view: string): string {
  return '```' + FENCE_LANG + '\n' + fenceBody(collection, view) + '\n```'
}

export const viewSchema = $nodeSchema(VIEW_NODE, () => ({
  attrs: {
    /** The collection page's uuid. */
    collection: { default: '' },
    /** The view's uuid; empty means "the collection's first view" (COL§9). */
    view: { default: '' },
    /** The fence body exactly as parsed; null for nodes made in the editor (R6-F45). */
    raw: { default: null },
  },
  group: 'block',
  parseDOM: [
    {
      tag: 'div.thicket-view',
      getAttrs: (el: HTMLElement) => ({
        collection: el.dataset.collection ?? '',
        view: el.dataset.view ?? '',
        raw: el.dataset.raw ?? null, // copy/paste keeps the fence bytes.
      }),
    },
  ],
  toDOM: (node) => [
    'div',
    {
      class: 'thicket-view',
      'data-collection': String(node.attrs.collection),
      'data-view': String(node.attrs.view),
      ...(node.attrs.raw != null ? { 'data-raw': node.attrs.raw } : {}),
    },
  ],
  parseMarkdown: {
    match: (node) => node.type === VIEW_MD,
    runner: (state, node, type) => {
      state.addNode(type, {
        collection: String(node.collection ?? ''),
        view: String(node.view ?? ''),
        raw: node.raw != null ? String(node.raw) : null, // the parsed body (R6-F45).
      })
    },
  },
  toMarkdown: {
    match: (node) => node.type.name === VIEW_NODE,
    runner: (state, node) => {
      // The parsed bytes come back unchanged; editor-made nodes build the corpus shape.
      const raw = typeof node.attrs.raw === 'string' ? node.attrs.raw : null
      state.addNode(
        'code',
        undefined,
        raw ?? fenceBody(String(node.attrs.collection ?? ''), String(node.attrs.view ?? '')),
        { lang: FENCE_LANG, meta: null },
      )
    },
  },
}))

/**
 * Remark plugin: rewrites ```thicket-view fences into `thicketView` mdast
 * nodes carrying the two keys. Stringify needs no handler: the node
 * serializes back to a plain code mdast node.
 */
export const remarkView = $remark('thicketView', () => () => (tree: unknown) => {
  convertViews(tree as MarkdownNode)
})

function convertViews(node: MarkdownNode): void {
  if (!node.children) return
  node.children = node.children.map((child) => {
    if (child.type === 'code' && child.lang === FENCE_LANG) {
      const attrs = attrLines(String(child.value ?? ''))
      return {
        type: VIEW_MD,
        collection: attrs.collection ?? '',
        view: attrs.view ?? '',
        raw: String(child.value ?? ''), // the fence body, kept for round-trip (R6-F45).
      } as unknown as MarkdownNode
    }
    convertViews(child)
    return child
  })
}

/**
 * The node view: a container for the app's portal-rendered embed. `onMount`
 * hands the container (and the ids) to the app when the view appears; the
 * attrs are fixed once written, so `update` never changes anything. Without
 * a callback the fence itself shows, so the block is never blank.
 */
export const createViewNodeView = (onMount?: EmbedMount, onUnmount?: EmbedUnmount) =>
  $view(viewSchema.node, () => {
    return (node: ProseNode, _view: EditorView) => {
      const dom = document.createElement('div')
      dom.className = 'thicket-view'
      const collection = String(node.attrs.collection)
      const viewId = String(node.attrs.view)
      dom.dataset.collection = collection
      dom.dataset.view = viewId

      const container = document.createElement('div')
      container.className = 'thicket-view-body'
      dom.append(container)

      if (onMount) {
        onMount(container, collection, viewId)
      } else {
        // No app renderer (harness, read-only contexts): show the fence. The
        // parsed bytes win over a rebuilt body (R6-F45).
        const raw = typeof node.attrs.raw === 'string' ? node.attrs.raw : null
        const pre = document.createElement('pre')
        pre.textContent =
          raw != null
            ? '```' + FENCE_LANG + '\n' + raw + '\n```'
            : viewFenceText(collection, viewId)
        container.append(pre)
      }

      return {
        dom,
        update: () => true,
        ignoreMutation: () => true, // the embed may rewrite its container...
        stopEvent: () => true, // every event inside stays in the embed (R6-F22)...
        destroy: () => onUnmount?.(container),
      }
    }
  })
