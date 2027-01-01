/**
 * The block action list (FE§8.1, §8.3 Block): defined once here, used by the
 * block menu, the Turn into toolbar and the slash menu, and exported through
 * the adapter as metadata (`BLOCK_ACTION_META`). Each command runs on the
 * current selection: the block under the caret, or every top-level block the
 * selection covers — Turn into, Duplicate and Delete apply to all of them
 * (FE§8.3).
 *
 * Commands return false when they cannot run (missing schema type, move at
 * the document edge) and dispatch their own transaction otherwise, leaving
 * the caret in the new block.
 */
import {
  Fragment,
  type Mark,
  type Node as ProseNode,
  type NodeType,
  type Schema,
} from '@milkdown/kit/prose/model'
import { TextSelection, type EditorState } from '@milkdown/kit/prose/state'
import type { EditorView } from '@milkdown/kit/prose/view'
import type { BlockActionMeta } from '../types'
import { formatWikiLink } from './wiki-link'
import { TOGGLE_NODE } from './toggle-node'
import { WIKI_NODE } from './wiki-link-node'
import { blockIndexAt } from './block-target'
import { deleteImage } from './image'
import { normalizeLinkAddress } from './link'
import { applyTableOp, type TableOp } from './table-tools'

/** Finds the first existing node type among candidate names. */
export function findType(schema: Schema, names: string[]): NodeType | undefined {
  for (const name of names) {
    const type = schema.nodes[name]
    if (type) return type
  }
  return undefined
}

/** One entry of the block action list (FE§8.1). */
export interface BlockAction extends BlockActionMeta {
  command: (view: EditorView) => boolean
}

type CommandFactory = (schema: Schema) => (view: EditorView) => boolean

/**
 * The action list spec: id, label and how to build the command from a schema.
 * The single source for both the runnable list (`blockActions`) and the
 * app-facing metadata (`BLOCK_ACTION_META`).
 */
const SPECS: ReadonlyArray<BlockActionMeta & { build: CommandFactory }> = [
  {
    id: 'text',
    label: 'Text',
    shortcut: 'Mod-Alt-0',
    build: turnInto(['paragraph'], {}),
  },
  {
    id: 'heading1',
    label: 'Heading 1',
    shortcut: 'Mod-Alt-1',
    build: turnInto(['heading', 'header'], { level: 1 }),
  },
  {
    id: 'heading2',
    label: 'Heading 2',
    shortcut: 'Mod-Alt-2',
    build: turnInto(['heading', 'header'], { level: 2 }),
  },
  {
    id: 'heading3',
    label: 'Heading 3',
    shortcut: 'Mod-Alt-3',
    build: turnInto(['heading', 'header'], { level: 3 }),
  },
  {
    id: 'bulletList',
    label: 'Bulleted list',
    shortcut: 'Mod-Alt-8',
    build: turnIntoList(['bulletList', 'bullet_list']),
  },
  {
    id: 'orderedList',
    label: 'Numbered list',
    shortcut: 'Mod-Alt-7',
    build: turnIntoList(['orderedList', 'ordered_list']),
  },
  {
    // This schema has no dedicated task list: a GFM task item is a bullet
    // list item with `checked` (slash.ts's makeTaskList works the same way).
    id: 'taskList',
    label: 'To-do list',
    build: turnIntoList(['bulletList', 'bullet_list'], true),
  },
  {
    id: 'quote',
    label: 'Quote',
    shortcut: 'Mod-Shift-B',
    build: turnIntoContainer(['blockquote'], {}),
  },
  {
    id: 'callout',
    label: 'Callout',
    build: turnIntoContainer(['thicket_callout'], {
      marker: 'NOTE',
      type: 'NOTE',
      title: '',
    }),
  },
  {
    id: 'toggle',
    label: 'Toggle',
    build: turnIntoContainer(['thicket_toggle'], { summary: 'Toggle' }),
  },
  { id: 'codeBlock', label: 'Code block', shortcut: 'Mod-Alt-C', build: turnIntoCode() },
  { id: 'duplicate', label: 'Duplicate', build: constant(duplicateBlocks) },
  { id: 'moveUp', label: 'Move up', build: constant(moveBlocks(-1)) },
  { id: 'moveDown', label: 'Move down', build: constant(moveBlocks(1)) },
  { id: 'delete', label: 'Delete', build: constant(deleteBlocks) },
]

/** The block action metadata for apps (FE§8.1): id, label and shortcut; the
 * commands stay inside the editor package and run via `EditorHandle.run`. */
export const BLOCK_ACTION_META: readonly BlockActionMeta[] = SPECS.map(
  ({ id, label, shortcut }) => ({
    id,
    label,
    ...(shortcut !== undefined ? { shortcut } : {}),
  }),
)

/** The Table row menu (FE§8.3), in menu order. The ids run through
 * `runEditorAction` (`table:<op>`); the editor reports which of them can
 * run in the menu request (FE§8.2: the app draws the list from this
 * metadata and leaves out what is missing), V1.1-T16b. */
export const TABLE_ROW_MENU: readonly BlockActionMeta[] = [
  { id: 'table:row-above', label: 'Insert row above' },
  { id: 'table:row-below', label: 'Insert row below' },
  { id: 'table:row-move-up', label: 'Move row up' },
  { id: 'table:row-move-down', label: 'Move row down' },
  { id: 'table:row-delete', label: 'Delete row' },
]

/** The Table column menu (FE§8.3), in menu order; same id convention as
 * `TABLE_ROW_MENU`. */
export const TABLE_COL_MENU: readonly BlockActionMeta[] = [
  { id: 'table:col-left', label: 'Insert column left' },
  { id: 'table:col-right', label: 'Insert column right' },
  { id: 'table:col-move-left', label: 'Move column left' },
  { id: 'table:col-move-right', label: 'Move column right' },
  { id: 'table:align-left', label: 'Align left' },
  { id: 'table:align-center', label: 'Align center' },
  { id: 'table:align-right', label: 'Align right' },
  { id: 'table:col-delete', label: 'Delete column' },
]

/** Builds the runnable block action list (FE§8.3 Block order). */
export function blockActions(schema: Schema): BlockAction[] {
  return SPECS.map(({ id, label, build }) => ({
    id,
    label,
    command: build(schema),
  }))
}

/** Runs one action by id; false when the id is unknown or the command
 * declined. The list comes from `blockActions(schema)`. */
export function runBlockAction(actions: BlockAction[], view: EditorView, id: string): boolean {
  const action = actions.find((candidate) => candidate.id === id)
  return action ? action.command(view) : false
}

/** Wraps a schema-independent command into a factory. */
function constant(command: (view: EditorView) => boolean): CommandFactory {
  return () => command
}

/**
 * Command factory: toggle an inline mark over the current selection (the
 * selection toolbar's Bold, Italic, Strikethrough and Inline code, FE§8.4).
 * Declines on an empty selection or a mark the schema lacks. A mark over the
 * whole selection comes off; otherwise it goes on.
 */
function toggleMark(markName: string): CommandFactory {
  return (schema) => {
    const markType = schema.marks[markName]
    if (!markType) return () => false
    return (view) => {
      const state = view.state
      const { from, to, empty } = state.selection
      if (empty) return false
      const stored = state.storedMarks
      const on =
        stored != null
          ? stored.some((mark) => mark.type === markType)
          : state.doc.rangeHasMark(from, to, markType)
      const tr = state.tr
      if (on) tr.removeMark(from, to, markType)
      else tr.addMark(from, to, markType.create())
      view.dispatch(tr.scrollIntoView())
      return true
    }
  }
}

/** The text action list (FE§8.1 marks): the selection toolbar's marks. Kept
 * out of `SPECS` so they never reach the Block menu. */
const TEXT_SPECS: ReadonlyArray<BlockActionMeta & { build: CommandFactory }> = [
  { id: 'bold', label: 'Bold', build: toggleMark('strong') },
  { id: 'italic', label: 'Italic', build: toggleMark('emphasis') },
  { id: 'strikethrough', label: 'Strikethrough', build: toggleMark('strike_through') },
  { id: 'inlineCode', label: 'Inline code', build: toggleMark('inlineCode') },
]

/** The text action metadata for apps (FE§8.1), same shape as
 * `BLOCK_ACTION_META`. */
export const TEXT_ACTION_META: readonly BlockActionMeta[] = TEXT_SPECS.map(({ id, label }) => ({
  id,
  label,
}))

/** Builds the runnable text action list. */
export function textActions(schema: Schema): BlockAction[] {
  return TEXT_SPECS.map(({ id, label, build }) => ({
    id,
    label,
    command: build(schema),
  }))
}

/** Runs any action by id — block first, then text (FE§8.1). `arg` carries
 * the href of `setLink` (V1.1-T13a). */
export function runEditorAction(view: EditorView, id: string, arg?: string): boolean {
  if (runBlockAction(blockActions(view.state.schema), view, id)) return true
  const action = textActions(view.state.schema).find((candidate) => candidate.id === id)
  if (action) return action.command(view)
  if (id === 'setLink') return setLink(view, arg ?? '')
  if (id === 'unsetLink') return unsetLink(view)
  if (id === 'deleteImage') return deleteImage(view)
  // Table menu actions (FE§8.3 Table row / Table column, V1.1-T16): the id
  // carries the op, e.g. `table:row-above`; it runs on the selection the
  // handle or an earlier op placed.
  if (id.startsWith('table:')) return applyTableOp(view, id.slice('table:'.length) as TableOp)
  return false
}

/** Puts the link mark over the selection with `href`, replacing a link the
 * range already carries (FE§8.3 Edit link, FE§8.4 dialog and paste). The
 * address rule decides: a rejected address declines. */
export function setLink(view: EditorView, href: string): boolean {
  const url = normalizeLinkAddress(href)
  if (url === null) return false
  const linkType = view.state.schema.marks.link
  if (!linkType) return false
  const { from, to, empty } = view.state.selection
  if (empty) return false
  const tr = view.state.tr.removeMark(from, to, linkType)
  view.dispatch(tr.addMark(from, to, linkType.create({ href: url })).scrollIntoView())
  return true
}

/** Takes the link mark off the selection; declines when the selection is
 * empty or carries no link. */
export function unsetLink(view: EditorView): boolean {
  const linkType = view.state.schema.marks.link
  if (!linkType) return false
  const { from, to, empty } = view.state.selection
  if (empty) return false
  if (!view.state.doc.rangeHasMark(from, to, linkType)) return false
  view.dispatch(view.state.tr.removeMark(from, to, linkType).scrollIntoView())
  return true
}

/**
 * The top-level blocks the selection covers, snapped to block boundaries:
 * their indices plus the range [start, end) around them. A caret selects the
 * single block it sits in.
 */
export function selectedBlocks(state: EditorState): {
  indices: number[]
  start: number
  end: number
} {
  const { $from, $to } = state.selection
  const first = blockIndexAt(state, $from.pos)
  // A position on a block boundary belongs to the block that starts there,
  // so the end of a selection is read one position back.
  const lastPos = $to.pos > $from.pos ? $to.pos - 1 : $to.pos
  const last = blockIndexAt(state, Math.max(0, lastPos))
  const indices: number[] = []
  for (let i = first; i <= last; i++) indices.push(i)
  let start = 0
  for (let k = 0; k < first; k++) start += state.doc.child(k).nodeSize
  let end = start
  for (let k = first; k <= last; k++) end += state.doc.child(k).nodeSize
  return { indices, start, end }
}

/** True when `node` or any descendant is a node of type `name`. */
function contains(node: ProseNode, name: string): boolean {
  return node.type.name === name || node.children.some((child) => contains(child, name))
}

/** True when the selection covers a block that Turn into Code block declines:
 * a list, a container or any other block that is not one piece of text. The
 * menus leave the action out there (Q-044). */
export function codeBlockDeclines(state: EditorState): boolean {
  return selectedBlocks(state).indices.some((index) => !state.doc.child(index).isTextblock)
}

/** True when `block` shows something its plain text would lose: a mark, or an
 * inline node other than text and hard break (R9-F31). */
function needsSource(block: ProseNode): boolean {
  return block.children.some(
    (child) => child.marks.length > 0 || !(child.isText || isHardBreak(child)),
  )
}

/** A textblock that shows only images (an uploaded image block, R9-F03). */
function isImageBlock(block: ProseNode): boolean {
  return block.isTextblock && contains(block, 'image') && block.textContent.trim() === ''
}

/** True when the caret or either selection end sits inside a table. */
function selectionInTable(state: EditorState): boolean {
  for (const $pos of [state.selection.$from, state.selection.$to]) {
    for (let depth = $pos.depth; depth >= 1; depth--) {
      if ($pos.node(depth).type.name === 'table') return true
    }
  }
  return false
}

function isListNode(node: ProseNode): boolean {
  return node.type.name === 'bullet_list' || node.type.name === 'ordered_list'
}

function isContainerNode(node: ProseNode): boolean {
  return (
    node.type.name === 'blockquote' ||
    node.type.name === 'thicket_callout' ||
    node.type.name === 'thicket_toggle'
  )
}

/** The shared Turn into guards (R9-F03): a table block, or the caret inside
 * one, is never converted; image-only blocks are declined except for Code. */
function turnGuards(
  view: EditorView,
  allowImages: boolean,
): { state: EditorState; indices: number[]; start: number; end: number } | null {
  const state = view.state
  if (selectionInTable(state)) return null
  const { indices, start, end } = selectedBlocks(state)
  if (indices.some((index) => state.doc.child(index).type.name === 'table')) return null
  if (!allowImages && indices.some((index) => isImageBlock(state.doc.child(index)))) return null
  return { state, indices, start, end }
}

/** Caret into the first replacement block (forward of its open token). */
function placeCaret(tr: EditorState['tr'], atStart: number): void {
  tr.setSelection(TextSelection.near(tr.doc.resolve(Math.max(0, atStart + 1)), 1))
}

/** Plain text as block content; ProseMirror has no empty text node (R9-F30). */
function textContent(schema: Schema, text: string): Fragment {
  return text === '' ? Fragment.empty : Fragment.from(schema.text(text))
}

/** The text a container shows above its blocks: a toggle's summary, a
 * callout's title. Losing the wrapper must not lose it (R9-F32). */
function leadText(container: ProseNode): string {
  return String(container.attrs.summary ?? container.attrs.title ?? '')
}

/** One block from inside a list item or container as the target kind. Only
 * text is converted; tables, code, quotes, dividers and images are kept
 * unchanged (R9-F32). */
function convertText(block: ProseNode, type: NodeType, attrs: Record<string, unknown>): ProseNode {
  const isText = block.isTextblock && block.type.name !== 'code_block' && !isImageBlock(block)
  return isText ? type.createChecked(attrs, block.content) : block
}

/** Flattens a list to one block per item paragraph, in order; nested lists
 * are included (R9-F03) and other blocks stay in place (R9-F32). */
function listToBlocks(
  listNode: ProseNode,
  type: NodeType,
  attrs: Record<string, unknown>,
): ProseNode[] {
  return listNode.children.flatMap((item) =>
    item.children.flatMap((child) =>
      isListNode(child) ? listToBlocks(child, type, attrs) : [convertText(child, type, attrs)],
    ),
  )
}

/** Unwraps a container into blocks (R9-F03); its lead text comes first. */
function containerToBlocks(
  schema: Schema,
  container: ProseNode,
  type: NodeType,
  attrs: Record<string, unknown>,
): ProseNode[] {
  const lead = leadText(container)
  const blocks = container.children.map((child) => convertText(child, type, attrs))
  return lead === '' ? blocks : [type.createChecked(attrs, textContent(schema, lead)), ...blocks]
}

/** The lines of a code block; the trailing terminator newline is dropped. */
function codeLines(block: ProseNode): string[] {
  const lines = block.textBetween(0, block.content.size).split('\n')
  if (lines.length > 1 && lines[lines.length - 1] === '') lines.pop()
  return lines
}

/** One block whose text is the code's lines joined by hard breaks (R9-F03). */
function codeToTextBlock(
  schema: Schema,
  block: ProseNode,
  type: NodeType,
  attrs: Record<string, unknown>,
): ProseNode {
  const breakType = findType(schema, ['hard_break', 'hardbreak'])
  // Text nodes are Nodes at runtime; the kit does not re-export the type.
  const children: ProseNode[] = []
  codeLines(block).forEach((line, i) => {
    if (i > 0 && breakType !== undefined) children.push(breakType.create())
    if (line !== '') children.push(schema.text(line))
  })
  return type.createChecked(attrs, Fragment.from(children.length > 0 ? children : undefined))
}

function isHardBreak(node: ProseNode): boolean {
  return node.type.name === 'hard_break' || node.type.name === 'hardbreak'
}

/** True when every `(` in `address` has its `)`. */
function balanced(address: string): boolean {
  let depth = 0
  for (const char of address) {
    if (char === '(') depth += 1
    else if (char === ')' && --depth < 0) return false
  }
  return depth === 0
}

/** The address part of a Markdown link or image, with its title if any. An
 * address with spaces or a lone parenthesis goes in `<>` (R9-F43). */
function linkTarget(address: unknown, title: unknown): string {
  const href = String(address ?? '')
  const target =
    /[\s<>]/.test(href) || !balanced(href) ? `<${href.replace(/[<>]/g, '\\$&')}>` : href
  return `(${target}${title ? ` "${String(title).replace(/["\\]/g, '\\$&')}"` : ''})`
}

/** Inline code between more backticks than it holds, padded with a space when
 * it begins or ends with one (R9-F43). */
function codeSource(inner: string): string {
  const runs: string[] = inner.match(/`+/g) ?? []
  let fence = '`'
  while (runs.includes(fence)) fence += '`'
  const pad = inner.startsWith('`') || inner.endsWith('`') ? ' ' : ''
  return `${fence}${pad}${inner}${pad}${fence}`
}

/** The Markdown source of one inline node, without its marks. */
function leafSource(node: ProseNode): string {
  if (node.isText) return node.text ?? ''
  if (isHardBreak(node)) return '\n'
  const { attrs } = node
  switch (node.type.name) {
    case 'image':
      return `![${String(attrs.alt ?? '')}]${linkTarget(attrs.src, attrs.title)}`
    case WIKI_NODE:
      return `${attrs.embed === true ? '!' : ''}${formatWikiLink({
        title: String(attrs.title ?? ''),
        pageId: attrs.pageId,
        target: String(attrs.target ?? ''),
      })}`
    case 'footnote_reference':
      return `[^${String(attrs.label)}]`
    case 'html':
      return String(attrs.value)
    default:
      return node.textContent
  }
}

/** The Markdown syntax of one mark around `inner`. */
function markSource(mark: Mark, inner: string): string {
  switch (mark.type.name) {
    case 'link':
      return `[${inner}]${linkTarget(mark.attrs.href, mark.attrs.title)}`
    case 'strong':
      return `**${inner}**`
    case 'emphasis':
      return `*${inner}*`
    case 'strike_through':
      return `~~${inner}~~`
    case 'inlineCode':
      return codeSource(inner)
    default:
      return inner
  }
}

/** The Markdown source of inline nodes (R9-F03, R9-F31). A mark is written once
 * around the whole run that carries it, the longest run outermost; inline code
 * takes no syntax inside it, so it goes innermost. */
function inlineSource(nodes: readonly ProseNode[], written: readonly Mark[] = []): string {
  let source = ''
  let at = 0
  while (at < nodes.length) {
    const open = nodes[at].marks.filter((mark) => !mark.isInSet(written))
    const outer = open.filter((mark) => mark.type.name !== 'inlineCode')
    let end = at + 1
    let widest: Mark | undefined
    for (const mark of outer.length > 0 ? outer : open) {
      let stop = at + 1
      while (stop < nodes.length && mark.isInSet(nodes[stop].marks)) stop += 1
      if (widest === undefined || stop > end) {
        widest = mark
        end = stop
      }
    }
    source +=
      widest === undefined
        ? leafSource(nodes[at])
        : markSource(widest, inlineSource(nodes.slice(at, end), [...written, widest]))
    at = end
  }
  return source
}

/** True when saving `heading` would lose part of it: a level 3 heading is one
 * line, so a line break is written as a space (R9-F40); a soft line break
 * survives as a character reference. A block of HTML lines reads back as
 * something else at any level (R9-F42). */
function headingCannotHold(heading: ProseNode): boolean {
  if (heading.type.name !== 'heading' && heading.type.name !== 'header') return false
  const oneLine = Number(heading.attrs.level) > 2
  return heading.children.some(
    (child) =>
      (oneLine && isHardBreak(child) && child.attrs.isInline !== true) ||
      (child.type.name === 'html' && String(child.attrs.value).includes('\n')),
  )
}

/** Command factory: convert the covered blocks to Text or a heading kind,
 * flattening lists and unwrapping containers (R9-F03). */
function turnInto(names: string[], attrs: Record<string, unknown>): CommandFactory {
  return (schema) => (view) => {
    const type = findType(schema, names)
    if (!type) return false
    const guards = turnGuards(view, false)
    if (guards === null) return false
    const { state, indices, start, end } = guards
    const replacements: ProseNode[] = []
    for (const index of indices) {
      const block = state.doc.child(index)
      if (isListNode(block)) replacements.push(...listToBlocks(block, type, attrs))
      else if (isContainerNode(block))
        replacements.push(...containerToBlocks(schema, block, type, attrs))
      else if (block.type.name === 'code_block')
        replacements.push(codeToTextBlock(schema, block, type, attrs))
      else if (block.isTextblock) replacements.push(type.createChecked(attrs, block.content))
      else return false // other blocks (view nodes and the like) are not converted
    }
    if (replacements.some(headingCannotHold)) return false
    const tr = state.tr.replaceWith(start, end, Fragment.from(replacements))
    placeCaret(tr, start)
    view.dispatch(tr.scrollIntoView())
    return true
  }
}

/** Command factory: put the covered blocks into one list (R9-F03): lists
 * keep their items and nesting with the type and `checked` changed, other
 * blocks become one item each (code: per line; containers: per child block). */
function turnIntoList(listNames: string[], task?: boolean): CommandFactory {
  return (schema) => (view) => {
    const list = findType(schema, listNames)
    const item = findType(schema, ['list_item'])
    const paragraph = findType(schema, ['paragraph'])
    if (!list || !item || !paragraph) return false
    const guards = turnGuards(view, false)
    if (guards === null) return false
    const { state, indices, start, end } = guards
    const orderedTarget = list.name === 'ordered_list'
    // Bullet lists keep the app's `-` marker (the schema default is `*`); a
    // numbered list keeps the number it starts at (R9-F45).
    const attrsFrom = (source: ProseNode | undefined): Record<string, unknown> => {
      if (!orderedTarget) return { marker: '-' }
      return source?.type === list ? { order: source.attrs.order } : {}
    }
    const head = state.doc.child(indices[0])
    const first = isContainerNode(head) && leadText(head) === '' ? head.firstChild : head
    const listAttrs = attrsFrom(first ?? undefined)
    const startAt = Number(listAttrs.order ?? 1)
    const itemAttrs = (number: number): Record<string, unknown> => ({
      label: orderedTarget ? `${number}.` : '\u2022',
      listType: orderedTarget ? 'ordered' : 'bullet',
      spread: false,
      checked: task === true ? false : null,
    })
    // Copied list items keep their blocks and nesting; the type and `checked`
    // change, in nested lists too (R9-F34): to-do keeps already-checked items,
    // others become unchecked (R9-F03). `spread` stays, or an item's
    // paragraphs would be saved as one.
    const convertItem = (source: ProseNode, number: number): ProseNode =>
      item.createChecked(
        {
          ...itemAttrs(number),
          spread: source.attrs.spread,
          checked: task === true ? source.attrs.checked === true : null,
        },
        source.children.map((child) =>
          isListNode(child)
            ? list.createChecked(
                { ...attrsFrom(child), spread: child.attrs.spread },
                child.children.map((nested, i) =>
                  convertItem(nested, Number(attrsFrom(child).order ?? 1) + i),
                ),
              )
            : child,
        ),
      )

    const items: ProseNode[] = []
    // A new item from a paragraph, a code line or a container's text.
    const addText = (content: Fragment): void => {
      items.push(
        item.createChecked(
          itemAttrs(startAt + items.length),
          paragraph.createChecked(null, content),
        ),
      )
    }
    const addItems = (sources: readonly ProseNode[]): void => {
      for (const source of sources) items.push(convertItem(source, startAt + items.length))
    }
    for (const index of indices) {
      const block = state.doc.child(index)
      if (isListNode(block)) {
        // Same items and nesting: they join the result list in order.
        addItems(block.children)
      } else if (block.type.name === 'code_block') {
        // One item per line; an empty line is an empty paragraph.
        for (const line of codeLines(block)) addText(textContent(schema, line))
      } else if (isContainerNode(block)) {
        // One item per text block, the lead text first (R9-F03); the items of a
        // wrapped list join in, and anything else declines (R9-F32).
        const lead = leadText(block)
        if (lead !== '') addText(textContent(schema, lead))
        for (const child of block.children) {
          if (isListNode(child)) addItems(child.children)
          else if (child.isTextblock && child.type.name !== 'code_block') addText(child.content)
          else return false
        }
      } else if (block.isTextblock) {
        addText(block.content)
      } else return false // other blocks (tables are guarded; view nodes stay)
    }
    if (items.length === 0) return false
    const tr = state.tr.replaceWith(start, end, list.createChecked(listAttrs, items))
    placeCaret(tr, start)
    view.dispatch(tr.scrollIntoView())
    return true
  }
}

/** Command factory: wrap the covered blocks in a container (R9-F03); lists
 * are wrapped unchanged, containers replaced not nested. */
function turnIntoContainer(names: string[], attrs: Record<string, unknown>): CommandFactory {
  return (schema) => (view) => {
    const type = findType(schema, names)
    if (!type) return false
    const paragraph = findType(schema, ['paragraph'])
    if (!paragraph) return false
    const guards = turnGuards(view, false)
    if (guards === null) return false
    const { state, indices, start, end } = guards
    // Replacing a wrapper by its own kind would only drop its attributes.
    if (indices.length === 1 && state.doc.child(indices[0]).type === type) return false
    // The blocks that go inside; container sources are unwrapped so the new
    // wrapper replaces them, not nests (R9-F03).
    const inner: ProseNode[] = []
    for (const index of indices) {
      const block = state.doc.child(index)
      if (!isContainerNode(block)) inner.push(block)
      else {
        // The lead text is kept as the first block.
        const lead = leadText(block)
        if (lead !== '') inner.push(paragraph.createChecked(null, textContent(schema, lead)))
        inner.push(...block.children)
      }
    }
    // A toggle cannot hold a toggle at any depth (MD§3.4): the inner one would
    // close the outer on the next load (R9-F32, R9-F41).
    if (type.name === TOGGLE_NODE && inner.some((block) => contains(block, TOGGLE_NODE)))
      return false
    const content = Fragment.from(inner.length > 0 ? inner : undefined)
    if (!type.validContent(content)) return false
    const wrapper = type.createChecked(attrs, content)
    const tr = state.tr.replaceWith(start, end, wrapper)
    placeCaret(tr, start)
    view.dispatch(tr.scrollIntoView())
    return true
  }
}

/** Command factory: turn the covered textblocks into code blocks; marks,
 * images, wiki links and the like are kept as their Markdown source (R9-F03,
 * R9-F31). */
function turnIntoCode(): CommandFactory {
  return (schema) => (view) => {
    const type = findType(schema, ['codeBlock', 'code_block'])
    if (!type) return false
    const guards = turnGuards(view, true) // images are serialized, not declined
    if (guards === null) return false
    const { state, indices, start, end } = guards
    // Code is code already; replacing it would drop its language (R9-F35).
    if (indices.every((index) => state.doc.child(index).type === type)) return false
    const replacements: ProseNode[] = []
    for (const index of indices) {
      const block = state.doc.child(index)
      if (!block.isTextblock) return false // see codeBlockDeclines (Q-044)
      if (block.type === type) {
        replacements.push(block)
        continue
      }
      const text = needsSource(block)
        ? inlineSource(block.children)
        : block.textBetween(0, block.content.size, '\n')
      replacements.push(type.createChecked({}, textContent(schema, text)))
    }
    const tr = state.tr.replaceWith(start, end, Fragment.from(replacements))
    placeCaret(tr, start)
    view.dispatch(tr.scrollIntoView())
    return true
  }
}

/** Duplicate: copy the covered blocks right after them. */
function duplicateBlocks(view: EditorView): boolean {
  const state = view.state
  const { indices, end } = selectedBlocks(state)
  const nodes = indices.map((index) => state.doc.child(index))
  view.dispatch(state.tr.insert(end, Fragment.fromArray(nodes)).scrollIntoView())
  return true
}

/** Command factory: shift the covered blocks up (-1) or down (+1) one place;
 * a move at the document edge is a no-op and returns false. */
function moveBlocks(delta: number): (view: EditorView) => boolean {
  return (view) => {
    const state = view.state
    const { indices, start, end } = selectedBlocks(state)
    const first = indices[0]
    const last = indices[indices.length - 1]
    if (delta < 0 && first === 0) return false
    if (delta > 0 && last === state.doc.childCount - 1) return false
    const nodes = indices.map((index) => state.doc.child(index))
    const tr = state.tr.delete(start, end)
    const after = tr.doc
    // The place the moved blocks land, measured on the document without
    // them: before the block above (up) or after the block below (down).
    let target = 0
    if (delta < 0) {
      for (let k = 0; k < first - 1; k++) target += after.child(k).nodeSize
    } else {
      for (let k = 0; k <= first; k++) target += after.child(k).nodeSize
    }
    tr.insert(target, Fragment.fromArray(nodes))
    // Caret into the first moved block.
    tr.setSelection(TextSelection.near(tr.doc.resolve(target + 1), 1))
    view.dispatch(tr.scrollIntoView())
    return true
  }
}

/** Delete: remove the covered blocks; an emptied document keeps one
 * paragraph to type in. */
function deleteBlocks(view: EditorView): boolean {
  const state = view.state
  const { start, end } = selectedBlocks(state)
  const tr = state.tr.delete(start, end)
  if (tr.doc.childCount === 0) {
    const paragraph = findType(state.schema, ['paragraph'])
    if (!paragraph) return false
    tr.insert(0, paragraph.create())
  }
  tr.setSelection(TextSelection.near(tr.doc.resolve(start), 1))
  view.dispatch(tr.scrollIntoView())
  return true
}
