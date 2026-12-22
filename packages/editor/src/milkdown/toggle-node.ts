/**
 * The `thicket_toggle` block node (M3-T01, specs/markdown.md §3.4): HTML
 * `<details>`/`<summary>` with a Markdown body. The blank line after the
 * summary is what lets the body parse as Markdown, so the merge works on
 * sibling nodes: the opening html node (`<details>` + `<summary>` line),
 * the blocks until the closing `</details>` html node, then the close.
 *
 * Multiple top-level toggles merge independently (first close wins); nested
 * details are not supported and degrade to raw html blocks.
 *
 * Serialization re-emits the three html/block shapes, so the built-in
 * serializer writes the original syntax. Untouched blocks keep their source
 * through preserveSource.
 */
import { $nodeSchema, $remark, $view } from '@milkdown/kit/utils'
import type { MarkdownNode } from '@milkdown/kit/transformer'
import type { Node as ProseNode } from '@milkdown/kit/prose/model'
import type { EditorView } from '@milkdown/kit/prose/view'
import { createAttrInput } from './attr-input'

/** ProseMirror node type name. */
export const TOGGLE_NODE = 'thicket_toggle'
/** Custom mdast node type name used between the document and remark. */
const TOGGLE_MD = 'thicketToggle'

/** Opening block: `<details>` optionally with attributes, then a summary line. */
const OPEN_RE = /^<details(?:\s[^>]*)?>\s*<summary>([\s\S]*?)<\/summary>\s*$/
/** Closing block: a lone `</details>`. */
const CLOSE_RE = /^\s*<\/details>\s*$/

export const toggleSchema = $nodeSchema(TOGGLE_NODE, () => ({
  attrs: {
    /** The summary text between `<summary>` and `</summary>`. */
    summary: { default: '' },
  },
  content: 'block+',
  group: 'block',
  parseDOM: [
    {
      tag: 'details.thicket-toggle',
      getAttrs: (el: HTMLElement) => ({ summary: el.dataset.summary ?? '' }),
    },
  ],
  toDOM: (node) => [
    'details',
    { class: 'thicket-toggle', open: 'open', 'data-summary': String(node.attrs.summary) },
    ['summary', {}, String(node.attrs.summary)],
    ['div', { class: 'thicket-toggle-body' }, 0],
  ],
  parseMarkdown: {
    match: (node) => node.type === TOGGLE_MD,
    runner: (state, node, type) => {
      state
        .openNode(type, { summary: String(node.summary ?? '') })
        .next((node.children ?? []) as MarkdownNode[])
        .closeNode()
    },
  },
  toMarkdown: {
    match: (node) => node.type.name === TOGGLE_NODE,
    runner: (state, node) => {
      const summary = String(node.attrs.summary ?? '')
      state.addNode('html', undefined, `<details>\n<summary>${summary}</summary>`)
      state.next(node.content)
      state.addNode('html', undefined, '</details>')
    },
  },
}))

/**
 * Remark plugin: merges `<details>` blocks with their Markdown body into
 * `thicketToggle` mdast nodes. Stringify needs no handler: the node
 * serializes back to plain html mdast nodes.
 */
export const remarkToggle = $remark('toggle', () => () => (tree: unknown) => {
  convertToggles(tree as MarkdownNode)
})

/**
 * Convert toggle groups in place. The tree handed to a transformer can itself
 * be a top-level block (segment parsing), so the root is converted by
 * mutation, not by replacement.
 */
function convertToggles(node: MarkdownNode): void {
  if (!node.children) return
  const next: MarkdownNode[] = []
  let i = 0
  while (i < node.children.length) {
    const toggle = mergeToggleAt(node.children, i)
    if (toggle) {
      next.push(toggle.node)
      i = toggle.end
    } else {
      convertToggles(node.children[i])
      next.push(node.children[i])
      i += 1
    }
  }
  node.children = next
}

/** Try to merge a toggle group starting at `start`; null when it is not one. */
function mergeToggleAt(
  children: MarkdownNode[],
  start: number,
): { node: MarkdownNode; end: number } | null {
  const openValue = htmlValue(children[start])
  if (openValue === null) return null
  const openMatch = OPEN_RE.exec(openValue)
  if (!openMatch) return null
  // Scan for the first lone `</details>`: multiple top-level toggles merge
  // independently; nested details are not supported.
  for (let j = start + 1; j < children.length; j++) {
    const value = htmlValue(children[j])
    if (value === null || !CLOSE_RE.test(value)) continue
    const body = children.slice(start + 1, j)
    return {
      node: {
        type: TOGGLE_MD,
        summary: openMatch[1] ?? '',
        children: body.length > 0 ? body : [{ type: 'paragraph', children: [] }],
      },
      end: j + 1,
    }
  }
  return null
}

/**
 * The html value of a node: a bare html node, or a paragraph wrapping exactly
 * one html node — `details` is not a CommonMark block tag, so `<details>`
 * blocks parse as inline html inside paragraphs.
 */
function htmlValue(node: MarkdownNode | undefined): string | null {
  if (!node) return null
  if (node.type === 'html' && typeof node.value === 'string') return node.value
  if (node.type === 'paragraph') {
    const kids = node.children ?? []
    if (kids.length === 1 && kids[0].type === 'html' && typeof kids[0].value === 'string') {
      return kids[0].value
    }
  }
  return null
}

/**
 * Node view (M3-T01): a real `<details>` so the summary toggles natively,
 * open by default so the body stays visible and editable while writing.
 * The summary text is an input; only the disclosure marker toggles.
 */
export const toggleView = $view(toggleSchema.node, () => {
  return (node: ProseNode, view: EditorView, getPos: () => number | undefined) => {
    const dom = document.createElement('details')
    dom.className = 'thicket-toggle'
    dom.open = true
    dom.dataset.summary = String(node.attrs.summary)

    const summary = document.createElement('summary')
    summary.className = 'thicket-toggle-summary'
    const input = createAttrInput(
      view,
      getPos,
      'summary',
      'Toggle summary',
      String(node.attrs.summary),
    )
    // Clicks and Space in the input must not open or close the block.
    input.addEventListener('click', (event) => event.preventDefault())
    input.addEventListener('keyup', (event) => event.preventDefault())
    summary.append(input)

    const body = document.createElement('div')
    body.className = 'thicket-toggle-body'
    dom.append(summary, body)

    return {
      dom,
      contentDOM: body,
      update: (updated: ProseNode) => {
        if (updated.type !== node.type) return false
        dom.dataset.summary = String(updated.attrs.summary)
        if (input.value !== updated.attrs.summary) input.value = String(updated.attrs.summary)
        return true
      },
      stopEvent: (event: Event) => summary.contains(event.target as Node),
      ignoreMutation: (mutation: { target: Node }) => !body.contains(mutation.target),
    }
  }
})
