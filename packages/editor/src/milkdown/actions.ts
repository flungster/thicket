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
  type Node as ProseNode,
  type NodeType,
  type Schema,
} from '@milkdown/kit/prose/model'
import { TextSelection, type EditorState } from '@milkdown/kit/prose/state'
import type { EditorView } from '@milkdown/kit/prose/view'
import type { BlockActionMeta } from '../types'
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
    build: turnInto(['paragraph'], {}),
  },
  {
    id: 'heading1',
    label: 'Heading 1',
    build: turnInto(['heading', 'header'], { level: 1 }),
  },
  {
    id: 'heading2',
    label: 'Heading 2',
    build: turnInto(['heading', 'header'], { level: 2 }),
  },
  {
    id: 'heading3',
    label: 'Heading 3',
    build: turnInto(['heading', 'header'], { level: 3 }),
  },
  {
    id: 'bulletList',
    label: 'Bulleted list',
    build: turnIntoList(['bulletList', 'bullet_list']),
  },
  {
    id: 'orderedList',
    label: 'Numbered list',
    build: turnIntoList(['orderedList', 'ordered_list']),
  },
  {
    // This schema has no dedicated task list: a GFM task item is a bullet
    // list item with `checked` (slash.ts's makeTaskList works the same way).
    id: 'taskList',
    label: 'To-do list',
    build: turnIntoList(['bulletList', 'bullet_list'], false),
  },
  {
    id: 'quote',
    label: 'Quote',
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
  {
    id: 'codeBlock',
    label: 'Code block',
    build: turnInto(['codeBlock', 'code_block'], {}),
  },
  { id: 'duplicate', label: 'Duplicate', build: constant(duplicateBlocks) },
  { id: 'moveUp', label: 'Move up', build: constant(moveBlocks(-1)) },
  { id: 'moveDown', label: 'Move down', build: constant(moveBlocks(1)) },
  { id: 'delete', label: 'Delete', build: constant(deleteBlocks) },
]

/** The block action metadata for apps (FE§8.1): id and label only; the
 * commands stay inside the editor package and run via `EditorHandle.run`. */
export const BLOCK_ACTION_META: readonly BlockActionMeta[] = SPECS.map(({ id, label }) => ({
  id,
  label,
}))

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

/** Command factory: convert the covered blocks to a simple block type. */
function turnInto(names: string[], attrs: Record<string, unknown>): CommandFactory {
  return (schema) => (view) => {
    const type = findType(schema, names)
    if (!type) return false
    const { start, end } = selectedBlocks(view.state)
    const tr = view.state.tr.setBlockType(start, end, type, attrs)
    view.dispatch(tr.scrollIntoView())
    return true
  }
}

/**
 * Command factory: put the covered blocks into one list, one item each; a
 * task list sets `checked: false` on every item. A list item holds
 * paragraphs, so a block whose content is not valid in one becomes a
 * paragraph of its content (or text).
 */
function turnIntoList(listNames: string[], checked?: boolean): CommandFactory {
  return (schema) => (view) => {
    const list = findType(schema, listNames)
    const item = findType(schema, ['list_item'])
    const paragraph = findType(schema, ['paragraph'])
    if (!list || !item || !paragraph) return false
    const state = view.state
    const { indices, start, end } = selectedBlocks(state)
    const asItem = (index: number): ProseNode => {
      const block = state.doc.child(index)
      // A list item holds paragraphs: take the content when it already is,
      // wrap inline content in one, else fall back to the block's text.
      let content
      if (item.validContent(block.content)) {
        content = block.content
      } else if (block.isTextblock) {
        content = Fragment.from(paragraph.createChecked(null, block.content))
      } else {
        const text = block.textBetween(0, block.content.size, '\n', '\n')
        content = Fragment.from(paragraph.createChecked(null, schema.text(text)))
      }
      return item.createChecked(checked === undefined ? null : { checked: false }, content)
    }
    const items = indices.map(asItem)
    const tr = state.tr.replaceWith(start, end, list.createChecked(null, items))
    // Caret into the first item's paragraph, forward of the new list's open.
    tr.setSelection(TextSelection.near(tr.doc.resolve(start + 1), 1))
    view.dispatch(tr.scrollIntoView())
    return true
  }
}

/** Command factory: wrap the covered blocks in a container (quote, callout,
 * toggle), keeping their content. A container whose content rule the blocks
 * do not satisfy makes the command decline. */
function turnIntoContainer(names: string[], attrs: Record<string, unknown>): CommandFactory {
  return (schema) => (view) => {
    const type = findType(schema, names)
    if (!type) return false
    const state = view.state
    const { start, end } = selectedBlocks(state)
    const inner = state.doc.slice(start, end).content
    if (!type.validContent(inner)) return false
    const wrapper = type.createChecked(attrs, inner)
    const tr = state.tr.delete(start, end).insert(start, wrapper)
    // Caret into the container's first block (forward of the open token).
    tr.setSelection(TextSelection.near(tr.doc.resolve(start + 1), 1))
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
