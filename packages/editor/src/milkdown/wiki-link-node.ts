/**
 * The `thicket_wikilink` inline node (M2-T08a): parse, serialize and render
 * `[[Title]]`, `[[Title|uuid]]` and Obsidian `[[target|alias]]` links
 * (specs/markdown.md §3.1, frontend.md §6).
 *
 * Parsing: a remark plugin splits `[[...]]` out of plain text nodes into a
 * custom `thicketWikiLink` mdast node; the schema's `parseMarkdown` maps it
 * to the inline node. Serialization is the mirror image: `toMarkdown` emits
 * the custom mdast node and a stringify handler writes the `[[...]]` text
 * byte-exact (the milkdown-patched remark-stringify merges handlers pushed
 * into the processor's `toMarkdownExtensions`). Untouched blocks keep their
 * source through preserveSource, like every other block.
 */
import { $nodeSchema, $remark, $view } from '@milkdown/kit/utils'
import type { Node as ProseNode } from '@milkdown/kit/prose/model'
import type { MarkdownNode } from '@milkdown/kit/transformer'

import { WIKI_LINK_RE, formatWikiLink, parseWikiLinkInner } from './wiki-link'

/** ProseMirror node type name. */
export const WIKI_NODE = 'thicket_wikilink'
/** Custom mdast node type name used between the document and remark. */
const WIKI_MD = 'thicketWikiLink'

export const wikiLinkSchema = $nodeSchema(WIKI_NODE, () => ({
  attrs: {
    title: { default: null },
    pageId: { default: null },
    target: { default: null },
    /** `![[...]]`, an embed (markdown.md §3.2). */
    embed: { default: false },
  },
  inline: true,
  group: 'inline',
  parseDOM: [
    {
      tag: `span[data-wikilink], a[data-wikilink]`,
      getAttrs: (el: HTMLElement) => ({
        title: el.dataset.title || null,
        pageId: el.dataset.pageId || null,
        target: el.dataset.target || null,
        embed: el.dataset.embed === 'true',
      }),
    },
  ],
  toDOM: (node) => [
    'span',
    {
      'data-wikilink': (node.attrs.pageId ?? node.attrs.target) as string,
      'data-title': (node.attrs.title ?? '') as string,
      'data-page-id': (node.attrs.pageId ?? '') as string,
      'data-target': (node.attrs.target ?? '') as string,
      'data-embed': String(node.attrs.embed),
    },
    (node.attrs.title ?? '') as string,
  ],
  parseMarkdown: {
    match: (node) => node.type === WIKI_MD,
    runner: (state, node, type) =>
      state.addNode(type, {
        title: (node.title as string) ?? null,
        pageId: (node.pageId as string) ?? null,
        target: (node.target as string) ?? null,
        embed: node.embed === true,
      }),
  },
  toMarkdown: {
    match: (node) => node.type.name === WIKI_NODE,
    runner: (state, node) =>
      state.addNode(WIKI_MD, undefined, undefined, {
        title: node.attrs.title,
        pageId: node.attrs.pageId,
        target: node.attrs.target,
        embed: node.attrs.embed,
      }),
  },
}))

/**
 * Remark plugin: splits `[[...]]` out of text nodes on parse and writes the
 * custom mdast node back as literal `[[...]]` text on stringify.
 */
export const remarkWikiLink = $remark(
  'wikiLink',
  () =>
    function () {
      const data = this.data() as { toMarkdownExtensions?: unknown[] }
      const extensions = (data.toMarkdownExtensions ??= []) as Array<{
        handlers: Record<string, typeof wikiLinkToString>
      }>
      extensions.push({ handlers: { [WIKI_MD]: wikiLinkToString } })
      return (tree, file) => {
        splitWikiLinks(tree as unknown as MarkdownNode, String(file))
      }
    },
)

function wikiLinkToString(
  node: MarkdownNode,
  _parent: unknown,
  state: { stack: string[] },
): string {
  const link = formatWikiLink({
    target: String(node.target ?? ''),
    title: String(node.title ?? ''),
    pageId: node.pageId ? String(node.pageId) : null,
  })
  const written = node.embed ? `!${link}` : link
  // A bare pipe would end the table cell.
  return state.stack.includes('tableCell') ? written.replaceAll('|', '\\|') : written
}

/** Recursively replace `[[...]]` occurrences in text nodes with mdast nodes. */
function splitWikiLinks(node: MarkdownNode, source: string): void {
  if (!node.children) return
  const next: MarkdownNode[] = []
  for (const child of node.children) {
    if (child.type === 'text' && typeof child.value === 'string' && child.value.includes('[[')) {
      next.push(...splitWikiText(child, source))
    } else {
      splitWikiLinks(child, source)
      next.push(child)
    }
  }
  node.children = next
}

function splitWikiText(text: MarkdownNode, source: string): MarkdownNode[] {
  const value = typeof text.value === 'string' ? text.value : ''
  // The parsed value has lost the backslash of `\![[`, so ask the source.
  const position = text.position as
    { start: { offset?: number }; end: { offset?: number } } | undefined
  const raw = source.slice(position?.start.offset ?? 0, position?.end.offset ?? 0)
  const escaped = Array.from(raw.matchAll(/(\\?)!\[\[/g), (m) => m[1] !== '')
  let bang = 0
  WIKI_LINK_RE.lastIndex = 0
  const out: MarkdownNode[] = []
  let last = 0
  let match: RegExpExecArray | null
  while ((match = WIKI_LINK_RE.exec(value)) !== null) {
    const embed = value[match.index - 1] === '!' && !escaped[bang++]
    const end = embed ? match.index - 1 : match.index
    if (end > last) {
      out.push({ ...text, value: value.slice(last, end) })
    }
    const parts = parseWikiLinkInner(match[1])
    out.push({
      type: WIKI_MD,
      target: parts.target,
      title: parts.title,
      pageId: parts.pageId,
      embed,
    } as MarkdownNode)
    last = match.index + match[0].length
  }
  if (last < value.length) out.push({ ...text, value: value.slice(last) })
  return out
}

/** Props the rendered link needs from the app. */
export interface WikiLinkRenderDeps {
  resolveLink: (id: string) => { title: string; exists: boolean } | undefined
  /** Title lookup for unresolved-form links. */
  resolveByTitle?: (title: string) => { pageId: string; title: string } | undefined
  onNavigate: (pageId: string) => void
}

/**
 * Build the link DOM: an `<a>` when the target resolves, a
 * `.wikilink-missing` span otherwise (markdown.md §3.1 rendering rules).
 * A link without a uuid (the stored form after resolution) is looked up
 * by title through resolveByTitle. Exported for tests.
 */
export function renderWikiLink(node: ProseNode, deps: WikiLinkRenderDeps): HTMLElement {
  let pageId = (node.attrs.pageId as string | null) ?? null
  let title = (node.attrs.title as string | null) ?? ''
  let exists = false
  if (pageId) {
    const resolved = deps.resolveLink(pageId)
    exists = resolved?.exists ?? false
    title = resolved?.title ?? title
  } else if (deps.resolveByTitle) {
    const hit = deps.resolveByTitle(title)
    if (hit?.pageId) {
      pageId = hit.pageId
      title = hit.title || title
      exists = true
    }
  }
  const dom = document.createElement(exists ? 'a' : 'span')
  dom.className = exists ? 'wikilink' : 'wikilink wikilink-missing'
  dom.dataset.wikilink = pageId ?? ''
  dom.dataset.title = title
  dom.textContent = title
  if (exists && pageId) {
    dom.setAttribute('role', 'link')
    dom.addEventListener('click', (event) => {
      event.preventDefault()
      deps.onNavigate(pageId)
    })
  }
  return dom
}

/** Node view plugin: renders every wikilink through `renderWikiLink`. */
export function createWikiLinkViewPlugin(deps: WikiLinkRenderDeps) {
  return $view(wikiLinkSchema.node, () => (node) => ({
    dom: renderWikiLink(node, deps),
  }))
}
