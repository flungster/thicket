/**
 * The block action list (FE§8.1, §8.3 Block): defined once here, used by the
 * block menu, the Turn into toolbar and the slash menu. Each command runs on
 * the current selection: the block under the caret, or every top-level block
 * the selection covers — Turn into, Duplicate and Delete apply to all of
 * them (FE§8.3).
 *
 * Commands return false when they cannot run (missing schema type, move at
 * the document edge) and dispatch their own transaction otherwise.
 */
import { Fragment, type Schema } from '@milkdown/kit/prose/model'
import type { EditorState } from '@milkdown/kit/prose/state'
import type { EditorView } from '@milkdown/kit/prose/view'
import { blockIndexAt } from './drag-handle'
import { findType } from './slash'

/** One entry of the block action list (FE§8.1). */
export interface BlockAction {
  id: string
  label: string
  shortcut?: string
  command: (view: EditorView) => boolean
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
function turnInto(
  schema: Schema,
  names: string[],
  attrs: Record<string, unknown>,
): (view: EditorView) => boolean {
  return (view) => {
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
 * paragraph of its text.
 */
function turnIntoList(
  schema: Schema,
  listNames: string[],
  checked?: boolean,
): (view: EditorView) => boolean {
  return (view) => {
    const list = findType(schema, listNames)
    const item = findType(schema, ['list_item'])
    if (!list || !item) return false
    const state = view.state
    const { indices, start, end } = selectedBlocks(state)
    const paragraph = findType(schema, ['paragraph'])
    if (!paragraph) return false
    const asItem = (index: number) => {
      const block = state.doc.child(index)
      // A list item holds paragraphs: take the content when it already is,
      // wrap inline content in one, else fall back to the block's text.
      let content: import('@milkdown/kit/prose/model').Fragment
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
    view.dispatch(tr.scrollIntoView())
    return true
  }
}

/** Command factory: wrap the covered blocks in a container (quote, callout,
 * toggle), keeping their content. A container whose content rule the blocks
 * do not satisfy makes the command decline. */
function turnIntoContainer(
  schema: Schema,
  names: string[],
  attrs: Record<string, unknown>,
): (view: EditorView) => boolean {
  return (view) => {
    const type = findType(schema, names)
    if (!type) return false
    const state = view.state
    const { start, end } = selectedBlocks(state)
    const inner = state.doc.slice(start, end).content
    if (!type.validContent(inner)) return false
    const wrapper = type.createChecked(attrs, inner)
    const tr = state.tr.delete(start, end).insert(start, wrapper)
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
  view.dispatch(tr.scrollIntoView())
  return true
}

/** Builds the block action list (FE§8.3 Block order) from the schema. */
export function blockActions(schema: Schema): BlockAction[] {
  return [
    { id: 'text', label: 'Text', command: turnInto(schema, ['paragraph'], {}) },
    {
      id: 'heading1',
      label: 'Heading 1',
      command: turnInto(schema, ['heading', 'header'], { level: 1 }),
    },
    {
      id: 'heading2',
      label: 'Heading 2',
      command: turnInto(schema, ['heading', 'header'], { level: 2 }),
    },
    {
      id: 'heading3',
      label: 'Heading 3',
      command: turnInto(schema, ['heading', 'header'], { level: 3 }),
    },
    {
      id: 'bulletList',
      label: 'Bulleted list',
      command: turnIntoList(schema, ['bulletList', 'bullet_list']),
    },
    {
      id: 'orderedList',
      label: 'Numbered list',
      command: turnIntoList(schema, ['orderedList', 'ordered_list']),
    },
    // This schema has no dedicated task list: a GFM task item is a bullet
    // list item with `checked` (slash.ts's makeTaskList works the same way).
    {
      id: 'taskList',
      label: 'To-do list',
      command: turnIntoList(schema, ['bulletList', 'bullet_list'], false),
    },
    { id: 'quote', label: 'Quote', command: turnIntoContainer(schema, ['blockquote'], {}) },
    {
      id: 'callout',
      label: 'Callout',
      command: turnIntoContainer(schema, ['thicket_callout'], {
        marker: 'NOTE',
        type: 'NOTE',
        title: '',
      }),
    },
    {
      id: 'toggle',
      label: 'Toggle',
      command: turnIntoContainer(schema, ['thicket_toggle'], { summary: 'Toggle' }),
    },
    {
      id: 'codeBlock',
      label: 'Code block',
      command: turnInto(schema, ['codeBlock', 'code_block'], {}),
    },
    { id: 'duplicate', label: 'Duplicate', command: duplicateBlocks },
    { id: 'moveUp', label: 'Move up', command: moveBlocks(-1) },
    { id: 'moveDown', label: 'Move down', command: moveBlocks(1) },
    { id: 'delete', label: 'Delete', command: deleteBlocks },
  ]
}

/** Runs one action by id; false when the id is unknown or the command
 * declined. The list comes from `blockActions(schema)`. */
export function runBlockAction(actions: BlockAction[], view: EditorView, id: string): boolean {
  const action = actions.find((candidate) => candidate.id === id)
  return action ? action.command(view) : false
}
