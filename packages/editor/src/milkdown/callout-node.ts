/**
 * The `thicket_callout` block node (M3-T01, specs/markdown.md §3.3): GitHub
 * alert blockquotes (`> [!NOTE]`) with an optional inline title.
 *
 * Parsing: a remark plugin turns a blockquote whose first line is plain text
 * of the form `[!TYPE] Title` into a `thicketCallout` mdast node; the schema
 * maps it to the block node with { marker, type, title }. The raw marker is
 * kept so unknown types (rendered as NOTE) survive editing. The marker line
 * shares its paragraph with the first body line (`text, break, text`), so the
 * transform splits that paragraph and drops the leading break.
 *
 * Serialization is the mirror image: the node emits a plain `blockquote`
 * mdast whose first paragraph re-emits the marker text, so the built-in
 * blockquote serializer writes the `> [!TYPE]` syntax. Untouched blocks keep
 * their source through preserveSource; re-serializing an edited callout adds
 * a blank quote line between marker and body, which is the same callout.
 *
 * Blockquotes whose marker line carries marks (e.g. emphasis in the title)
 * stay ordinary blockquotes: the title would not survive as plain text.
 */
import { $nodeSchema, $remark, $view } from '@milkdown/kit/utils'
import type { MarkdownNode } from '@milkdown/kit/transformer'
import type { Node as ProseNode } from '@milkdown/kit/prose/model'
import type { EditorView } from '@milkdown/kit/prose/view'

import { createAttrInput } from './attr-input'
import { CALLOUT_TYPES, calloutType, formatCalloutMarker } from './callout'

/** ProseMirror node type name. */
export const CALLOUT_NODE = 'thicket_callout'
/** Custom mdast node type name used between the document and remark. */
const CALLOUT_MD = 'thicketCallout'
/** Custom mdast node for the marker paragraph text (stringify handler). */
const CALLOUT_MARKER_MD = 'thicketCalloutMarker'

/** The marker must be the whole first line, plain text only. */
const MARKER_RE = /^\[!([A-Za-z]+)\](?:[ \t]+(.*))?$/

export const calloutSchema = $nodeSchema(CALLOUT_NODE, () => ({
  attrs: {
    /** Raw marker as typed, e.g. `MYSTERY`; serialization uses this verbatim. */
    marker: { default: 'NOTE' },
    /** Normalized render type (unknown markers render as NOTE). */
    type: { default: 'NOTE' },
    title: { default: '' },
  },
  content: 'block+',
  group: 'block',
  parseDOM: [{ tag: 'div.thicket-callout' }],
  toDOM: (node) => [
    'div',
    {
      class: 'thicket-callout',
      'data-callout': String(node.attrs.type),
    },
    0,
  ],
  parseMarkdown: {
    match: (node) => node.type === CALLOUT_MD,
    runner: (state, node, type) => {
      const marker = String(node.marker ?? 'NOTE')
      state
        .openNode(type, {
          marker,
          type: calloutType(marker),
          title: String(node.title ?? ''),
        })
        .next((node.children ?? []) as MarkdownNode[])
        .closeNode()
    },
  },
  toMarkdown: {
    match: (node) => node.type.name === CALLOUT_NODE,
    runner: (state, node) => {
      // Emit a blockquote whose first paragraph is the marker (via a custom
      // mdast node with a raw stringify handler — remark-stringify would
      // escape the `[` of a plain text node), then the callout body.
      state.openNode('blockquote')
      state.openNode('paragraph')
      state.addNode(CALLOUT_MARKER_MD, undefined, undefined, {
        marker: String(node.attrs.marker ?? 'NOTE'),
        title: String(node.attrs.title ?? ''),
      })
      state.closeNode()
      state.next(node.content)
      state.closeNode()
    },
  },
}))

/**
 * Remark plugin: rewrites alert blockquotes into `thicketCallout` mdast nodes
 * on parse and registers the marker's raw stringify handler.
 */
export const remarkCallout = $remark(
  'callout',
  () =>
    function () {
      const data = this.data() as { toMarkdownExtensions?: unknown[] }
      const extensions = (data.toMarkdownExtensions ??= []) as Array<{
        handlers: Record<string, (node: MarkdownNode) => string>
      }>
      // Guard against duplicate registration across parse passes.
      if (
        !extensions.some(
          (extension) => extension.handlers && CALLOUT_MARKER_MD in extension.handlers,
        )
      ) {
        extensions.push({
          handlers: {
            [CALLOUT_MARKER_MD]: (node: MarkdownNode) =>
              formatCalloutMarker(String(node.marker ?? 'NOTE'), String(node.title ?? '')),
          },
        })
      }
      return (tree: unknown) => {
        convertCallouts(tree as MarkdownNode)
      }
    },
)

/**
 * Convert alert blockquotes to `thicketCallout` in place. The tree handed to
 * a transformer can itself be a top-level block (segment parsing), so the
 * root is converted by mutation, not by replacement.
 */
function convertCallouts(node: MarkdownNode): void {
  const callout = toCalloutMd(node)
  if (callout) {
    node.type = CALLOUT_MD
    node.marker = callout.marker
    node.title = callout.title
    node.children = callout.children
    return
  }
  if (!node.children) return
  node.children = node.children.flatMap((child) => {
    const nested = toCalloutMd(child)
    if (nested) return [nested]
    convertCallouts(child)
    return [child]
  })
}

interface MarkerSplit {
  marker: string
  title: string
  /** Inline children after the marker line, leading line breaks dropped. */
  rest: MarkdownNode[]
}

/** Blockquote with a plain-text `[!TYPE] Title` first line → callout mdast. */
function toCalloutMd(blockquote: MarkdownNode): MarkdownNode | null {
  if (blockquote.type !== 'blockquote') return null
  const children = blockquote.children ?? []
  const first = children[0]
  if (!first || first.type !== 'paragraph') return null
  const split = splitMarkerLine(first)
  if (!split) return null

  const body: MarkdownNode[] = []
  // The marker shares its paragraph with the first body line: keep whatever
  // follows the line break as that paragraph's content.
  if (split.rest.length > 0) body.push({ type: 'paragraph', children: split.rest })
  body.push(...children.slice(1))
  if (body.length === 0) body.push({ type: 'paragraph', children: [] })
  return {
    type: CALLOUT_MD,
    marker: split.marker,
    title: split.title,
    children: body,
  }
}

function splitMarkerLine(paragraph: MarkdownNode): MarkerSplit | null {
  const kids = paragraph.children ?? []
  if (kids[0]?.type !== 'text') return null
  // The marker line ends at the first break; everything before it must be
  // plain text — marks (a bolded title, say) would not survive as plain text.
  let end = 0
  while (end < kids.length && kids[end].type !== 'break') {
    if (kids[end].type !== 'text') return null
    end += 1
  }
  const value = kids
    .slice(0, end)
    .map((kid) => kid.value ?? '')
    .join('')
  const match = MARKER_RE.exec(value)
  if (!match) return null
  // Skip the break that separated the marker from the body, if any.
  return {
    marker: String(match[1]).toUpperCase(),
    title: match[2] ?? '',
    rest: kids.slice(end + 1),
  }
}

/**
 * Node view (M3-T01): marker row with the type picker and the optional
 * title, body content in its own element so children stay editable. The
 * picker rewrites the marker and type attrs; unknown parsed markers keep
 * their raw text until the user picks a type.
 */
export const calloutView = $view(calloutSchema.node, () => {
  return (node: ProseNode, _view: EditorView, getPos: () => number | undefined) => {
    const dom = document.createElement('div')
    dom.className = 'thicket-callout'
    dom.dataset.callout = String(node.attrs.type)

    const markerRow = document.createElement('div')
    markerRow.className = 'thicket-callout-marker'

    const label = document.createElement('span')
    label.className = 'thicket-callout-type'
    label.textContent = String(node.attrs.type)

    const picker = document.createElement('select')
    picker.className = 'thicket-callout-picker'
    picker.setAttribute('aria-label', 'Callout type')
    for (const type of CALLOUT_TYPES) {
      const option = document.createElement('option')
      option.value = type
      option.textContent = type
      picker.appendChild(option)
    }
    picker.value = String(node.attrs.type)
    picker.disabled = !_view.editable
    picker.addEventListener('change', () => {
      const type = picker.value
      const pos = getPos()
      if (pos === undefined || pos === null) return
      _view.dispatch(
        _view.state.tr.setNodeMarkup(pos, undefined, {
          ...node.attrs,
          marker: type,
          type,
        }),
      )
    })

    const titleEl = createAttrInput(
      _view,
      getPos,
      'title',
      'Callout title',
      String(node.attrs.title),
    )
    titleEl.className = 'thicket-callout-title'

    markerRow.append(label, picker, titleEl)

    const content = document.createElement('div')
    content.className = 'thicket-callout-body'
    dom.append(markerRow, content)

    return {
      dom,
      contentDOM: content,
      update: (updated: ProseNode) => {
        if (updated.type !== node.type) return false
        dom.dataset.callout = String(updated.attrs.type)
        label.textContent = String(updated.attrs.type)
        picker.value = String(updated.attrs.type)
        if (titleEl.value !== updated.attrs.title) titleEl.value = String(updated.attrs.title)
        node = updated
        return true
      },
      stopEvent: (event: Event) => markerRow.contains(event.target as Node),
      ignoreMutation: (mutation: { target: Node }) => !content.contains(mutation.target),
    }
  }
})
