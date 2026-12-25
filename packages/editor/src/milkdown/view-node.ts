/**
 * The `thicket_view` block node (M5-T08a, specs/markdown.md §3.5): a
 * ```thicket-view fence carrying `collection:` and `view:` keys. Other
 * renderers see the fence as code; the editor renders it as a live view
 * through the app-provided `renderCollectionView`. Without that prop the node
 * shows the fence it stands for, so the block is never blank.
 *
 * The fence is a standard mdast `code` node, so no tree rewrite is needed:
 * parseMarkdown matches on the language and toMarkdown re-emits the same
 * fence, byte-identical for the corpus shapes (COL corpus, roundtrip).
 */
import { $nodeSchema, $remark, $view } from '@milkdown/kit/utils'
import type { MarkdownNode } from '@milkdown/kit/transformer'
import { flushSync } from 'react-dom'
import { createRoot, type Root } from 'react-dom/client'
import type { Node as ProseNode } from '@milkdown/kit/prose/model'
import type { EditorView } from '@milkdown/kit/prose/view'
import type { ThicketEditorProps } from '../types'

/** ProseMirror node type name. */
export const VIEW_NODE = 'thicket_view'
/** The fence's info string; exactly this, nothing else (MD§3.5). */
const FENCE_LANG = 'thicket-view'
/** Custom mdast node type name used between the document and remark: the
 * parser takes the first matching rule, so the fence is rewritten to its own
 * type before commonmark's code-block rule sees it (like callout and toggle). */
const VIEW_MD = 'thicketView'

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

export const viewSchema = $nodeSchema(VIEW_NODE, () => ({
  attrs: {
    /** The collection page's uuid. */
    collection: { default: '' },
    /** The view's uuid; empty means "the collection's first view" (COL§9). */
    view: { default: '' },
  },
  group: 'block',
  parseDOM: [
    {
      tag: 'div.thicket-view',
      getAttrs: (el: HTMLElement) => ({
        collection: el.dataset.collection ?? '',
        view: el.dataset.view ?? '',
      }),
    },
  ],
  toDOM: (node) => [
    'div',
    {
      class: 'thicket-view',
      'data-collection': String(node.attrs.collection),
      'data-view': String(node.attrs.view),
    },
  ],
  parseMarkdown: {
    match: (node) => node.type === VIEW_MD,
    runner: (state, node, type) => {
      state.addNode(type, {
        collection: String(node.collection ?? ''),
        view: String(node.view ?? ''),
      })
    },
  },
  toMarkdown: {
    match: (node) => node.type.name === VIEW_NODE,
    runner: (state, node) => {
      state.addNode(
        'code',
        undefined,
        fenceBody(String(node.attrs.collection ?? ''), String(node.attrs.view ?? '')),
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
      } as unknown as MarkdownNode
    }
    convertViews(child)
    return child
  })
}

/**
 * The node view: a container the app's React tree renders into through
 * `renderCollectionView`. The prop is read through a getter so a re-created
 * callback needs no editor restart. `destroy` unmounts the React root.
 */
export const createViewNodeView = (getRender: () => ThicketEditorProps['renderCollectionView']) =>
  $view(viewSchema.node, () => {
    return (node: ProseNode, _view: EditorView, _getPos: () => number | undefined) => {
      const dom = document.createElement('div')
      dom.className = 'thicket-view'
      const collection = String(node.attrs.collection)
      const viewId = String(node.attrs.view)
      dom.dataset.collection = collection
      dom.dataset.view = viewId

      const container = document.createElement('div')
      container.className = 'thicket-view-body'
      dom.append(container)

      let root: Root | undefined
      const render = getRender()
      if (render) {
        root = createRoot(container)
        // Synchronous: the node view's DOM must hold the view by the time
        // ProseMirror finishes the update, and flushSync keeps React from
        // warning about updates outside act()-less contexts.
        flushSync(() => {
          root?.render(render(collection, viewId))
        })
      } else {
        // No app renderer (harness, read-only contexts): show the fence.
        const pre = document.createElement('pre')
        pre.textContent = '```' + FENCE_LANG + '\n' + fenceBody(collection, viewId) + '\n```'
        container.append(pre)
      }

      return {
        dom,
        update: (updated: ProseNode) => {
          if (updated.type !== node.type) return false
          const nextCollection = String(updated.attrs.collection)
          const nextView = String(updated.attrs.view)
          if (nextCollection === collection && nextView === viewId) {
            return true
          }
          return false
        },
        ignoreMutation: (mutation: { target: Node }) => !container.contains(mutation.target),
        destroy: () => root?.unmount(),
      }
    }
  })
