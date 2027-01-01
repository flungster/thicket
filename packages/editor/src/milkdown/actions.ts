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

/** True when `node` or any descendant is an image node. */
function containsImage(node: ProseNode): boolean {
  if (node.type.name === 'image') return true
  let found = false
  node.forEach((child) => {
    if (!found && containsImage(child)) found = true
  })
  return found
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
  return block.isTextblock && containsImage(block) && block.textContent.trim() === ''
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

/** Flattens a list to one block per item paragraph, in order; nested lists
 * are included (R9-F03). */
function listToBlocks(
  schema: Schema,
  listNode: ProseNode,
  type: NodeType,
  attrs: Record<string, unknown>,
): ProseNode[] {
  const out: ProseNode[] = []
  function visitItem(item: ProseNode): void {
    item.forEach((child) => {
      if (isListNode(child)) child.forEach((nested) => visitItem(nested as ProseNode))
      else if (child.isTextblock) out.push(type.createChecked(attrs, child.content))
      else out.push(type.createChecked(attrs, textContent(schema, child.textContent)))
    })
  }
  listNode.forEach((item) => visitItem(item))
  if (out.length === 0) {
    const empty = type.createAndFill(attrs)
    if (empty !== null) out.push(empty)
  }
  return out
}

/** Unwraps a container into blocks (R9-F03): textblocks become the target
 * kind, other children stay as they are; a toggle's summary is the first. */
function containerToBlocks(
  schema: Schema,
  containerNode: ProseNode,
  type: NodeType,
  attrs: Record<string, unknown>,
): ProseNode[] {
  const out: ProseNode[] = []
  if (containerNode.type.name === 'thicket_toggle') {
    const summary = String(containerNode.attrs.summary ?? '')
    if (summary !== '') out.push(type.createChecked(attrs, textContent(schema, summary)))
  }
  containerNode.forEach((child) => {
    if (child.isTextblock && child.type.name !== 'code_block')
      out.push(type.createChecked(attrs, child.content))
    else if (child.type.name === 'code_block') out.push(codeToTextBlock(schema, child, type, attrs))
    else out.push(child)
  })
  if (out.length === 0) {
    const empty = type.createAndFill(attrs)
    if (empty !== null) out.push(empty)
  }
  return out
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

/** The address part of a Markdown link or image, with its title if any. */
function linkTarget(address: unknown, title: unknown): string {
  return `(${String(address ?? '')}${title ? ` "${String(title)}"` : ''})`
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
      return `\`${inner}\``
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
      if (isListNode(block)) replacements.push(...listToBlocks(schema, block, type, attrs))
      else if (isContainerNode(block))
        replacements.push(...containerToBlocks(schema, block, type, attrs))
      else if (block.type.name === 'code_block')
        replacements.push(codeToTextBlock(schema, block, type, attrs))
      else if (block.isTextblock) replacements.push(type.createChecked(attrs, block.content))
      else return false // other blocks (view nodes and the like) are not converted
    }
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

    let count = 0
    // Fresh items (from paragraphs, code lines or container children).
    const freshAttrs = (): Record<string, unknown> => {
      count += 1
      return {
        label: orderedTarget ? `${count}.` : '\u2022',
        listType: orderedTarget ? 'ordered' : 'bullet',
        spread: false,
        checked: task === true ? false : null,
      }
    }
    // Copied list items keep their nesting; the type and `checked` change:
    // to-do keeps already-checked items, others become unchecked (R9-F03).
    const copiedAttrs = (source: ProseNode): Record<string, unknown> => ({
      ...freshAttrs(),
      checked: task === true ? source.attrs.checked === true : null,
    })

    const items: ProseNode[] = []
    for (const index of indices) {
      const block = state.doc.child(index)
      if (isListNode(block)) {
        // Same items and nesting: they join the result list in order.
        block.forEach((sourceItem) =>
          items.push(item.createChecked(copiedAttrs(sourceItem), sourceItem.content)),
        )
      } else if (block.type.name === 'code_block') {
        // One item per line; an empty line is an empty paragraph.
        for (const line of codeLines(block)) {
          const content = Fragment.from(paragraph.createChecked(null, textContent(schema, line)))
          items.push(item.createChecked(freshAttrs(), content))
        }
      } else if (isContainerNode(block)) {
        // One item per child block; a toggle's summary is the first (R9-F03).
        if (block.type.name === 'thicket_toggle') {
          const summary = String(block.attrs.summary ?? '')
          if (summary !== '')
            items.push(
              item.createChecked(
                freshAttrs(),
                Fragment.from(paragraph.createChecked(null, textContent(schema, summary))),
              ),
            )
        }
        block.content.forEach((child) => {
          if (child.isTextblock && child.type.name === 'paragraph')
            items.push(item.createChecked(freshAttrs(), Fragment.from(child)))
          else if (child.isTextblock)
            items.push(
              item.createChecked(
                freshAttrs(),
                Fragment.from(paragraph.createChecked(null, child.content)),
              ),
            )
          else
            items.push(
              item.createChecked(
                freshAttrs(),
                Fragment.from(paragraph.createChecked(null, textContent(schema, textOf(child)))),
              ),
            )
        })
      } else if (block.isTextblock) {
        items.push(
          item.createChecked(
            freshAttrs(),
            Fragment.from(paragraph.createChecked(null, block.content)),
          ),
        )
      } else return false // other blocks (tables are guarded; view nodes stay)
    }
    if (items.length === 0) return false
    // Bullet lists keep the app's `-` marker (the schema default is `*`).
    const listAttrs = orderedTarget ? null : { marker: '-' }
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
    // The blocks that go inside; container sources are unwrapped so the new
    // wrapper replaces them, not nests (R9-F03).
    const inner: ProseNode[] = []
    for (const index of indices) {
      const block = state.doc.child(index)
      if (!isContainerNode(block)) inner.push(block)
      else {
        // A toggle's summary is kept as the first block.
        if (block.type.name === 'thicket_toggle') {
          const summary = String(block.attrs.summary ?? '')
          if (summary !== '')
            inner.push(paragraph.createChecked(null, textContent(schema, summary)))
        }
        block.content.forEach((child) => inner.push(child))
      }
    }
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
    const replacements: ProseNode[] = []
    for (const index of indices) {
      const block = state.doc.child(index)
      if (!block.isTextblock) return false // lists and containers are not turned into code here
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

/** The plain text of a block for item fallbacks (lines joined with breaks). */
function textOf(block: ProseNode): string {
  return block.textBetween(0, block.content.size, '\n', ' ')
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
