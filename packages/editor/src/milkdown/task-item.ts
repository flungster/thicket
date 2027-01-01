/**
 * GFM task items (markdown.md §1): a list item whose `checked` attribute is
 * set gets a checkbox.
 */
import { listItemSchema } from '@milkdown/kit/preset/commonmark'
import { extendListItemSchemaForTask } from '@milkdown/kit/preset/gfm'
import { newlineInCode } from '@milkdown/kit/prose/commands'
import { splitListItem } from '@milkdown/kit/prose/schema-list'
import { Plugin } from '@milkdown/kit/prose/state'
import type { Node as ProseNode } from '@milkdown/kit/prose/model'
import { $prose, $view } from '@milkdown/kit/utils'

export const taskItemView = $view(listItemSchema.node, () => (initial, view, getPos) => {
  let node = initial
  const isTask = node.attrs.checked != null
  const li = document.createElement('li')
  if (!isTask) {
    return {
      dom: li,
      contentDOM: li,
      update: (next: ProseNode) => next.type === node.type && next.attrs.checked == null,
    }
  }
  li.dataset.itemType = 'task'
  const box = document.createElement('input')
  box.type = 'checkbox'
  box.contentEditable = 'false'
  box.setAttribute('aria-label', 'Done')
  box.checked = node.attrs.checked === true
  box.addEventListener('change', () => {
    const pos = getPos()
    if (pos === undefined || !view.editable) {
      box.checked = node.attrs.checked === true
      return
    }
    view.dispatch(view.state.tr.setNodeAttribute(pos, 'checked', box.checked))
  })
  const content = document.createElement('div')
  li.append(box, content)
  return {
    dom: li,
    contentDOM: content,
    update: (next: ProseNode) => {
      if (next.type !== node.type || next.attrs.checked == null) return false
      node = next
      box.checked = node.attrs.checked === true
      return true
    },
    stopEvent: (event: Event) => event.target === box,
    ignoreMutation: (mutation: { target: Node }) => !content.contains(mutation.target),
  }
})

/** Only line breaks and spaces: nothing Markdown would keep. */
function writesNothing(paragraph: ProseNode): boolean {
  let nothing = true
  paragraph.forEach((child) => {
    nothing &&= child.type.name === 'hardbreak' || (child.isText && !child.text?.trim())
  })
  return nothing
}

/**
 * GFM needs something after a checkbox: `- [ ]` alone reads back as text, and
 * Milkdown throws on writing it. An empty task item is written with an encoded
 * space. Use after gfm, whose writer this wraps.
 *
 * Any item that starts with a heading, a list or the like is given an empty
 * paragraph in front on load. It is not written back: the empty line it makes
 * would end the item before the block (R9-F47).
 */
export const emptyTaskItem = extendListItemSchemaForTask.extendSchema((previous) => (ctx) => {
  const base = previous(ctx)
  return {
    ...base,
    toMarkdown: {
      ...base.toMarkdown,
      runner: (state, node) => {
        const first = node.firstChild
        const empty = first?.type.name === 'paragraph' && writesNothing(first)
        const task = node.attrs.checked != null
        // A rule stays below the paragraph: `- ***` would read as a rule alone.
        const filler =
          !task &&
          first?.type.name === 'paragraph' &&
          first.childCount === 0 &&
          node.childCount > 1 &&
          !['paragraph', 'hr'].includes(node.child(1).type.name)
        if (!filler && !(task && empty)) {
          base.toMarkdown.runner(state, node)
          return
        }
        const { label, listType, spread, checked } = node.attrs
        state.openNode('listItem', undefined, { label, listType, spread, checked })
        if (task) state.addNode('paragraph', [{ type: 'html', value: '&#x20;' }])
        node.forEach((child, _offset, index) => {
          if (index > 0) state.next(child)
        })
        state.closeNode()
      },
    },
  }
})

/** Enter in a task item starts an unchecked one. */
export const taskItemEnter = $prose(
  (ctx) =>
    new Plugin({
      props: {
        handleKeyDown(view, event) {
          if (event.key !== 'Enter' || event.shiftKey) return false
          const { $from } = view.state.selection
          // In code, Enter is a new line, not a new list item.
          if ($from.parent.type.spec.code) return newlineInCode(view.state, view.dispatch)
          const item = listItemSchema.type(ctx)
          const parent = $from.node(-1)
          if (parent?.type !== item || parent.attrs.checked == null) return false
          if ($from.parent.content.size === 0) return false
          return splitListItem(item, { ...parent.attrs, checked: false })(view.state, view.dispatch)
        },
      },
    }),
)
