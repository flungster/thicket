import { describe, expect, it } from 'vitest'
import { TextSelection } from '@milkdown/kit/prose/state'
import type { Node as ProseNode } from '@milkdown/kit/prose/model'
import { createMilkdown } from './create'
import { editorViewCtx } from '../pm'

async function makeEditor(markdown: string) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown)
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view }
}

/** What a saved page reads back as: every node's type and own text. */
async function reread(markdown: string) {
  const { instance, view } = await makeEditor(markdown)
  const nodes: string[] = []
  view.state.doc.descendants((node: ProseNode) => {
    const task = node.attrs.checked != null ? '(task)' : ''
    nodes.push(node.isText ? `"${node.text}"` : node.type.name + task)
  })
  await instance.destroy()
  return nodes
}

describe('a task item with nothing to see', () => {
  it.each(['line break', 'spaces'])('saves one holding only %s', async (content) => {
    const { instance, view } = await makeEditor('- [ ] x\n')
    const start = 3
    const { schema } = view.state
    view.dispatch(
      view.state.tr.replaceWith(
        start,
        start + 1,
        content === 'spaces' ? schema.text('  ') : schema.nodes.hardbreak.create(),
      ),
    )
    const saved = instance.getMarkdown()
    expect(await reread(saved)).toEqual(['bullet_list', 'list_item(task)', 'paragraph'])
    await instance.destroy()
  })
})

describe('an empty nested list item', () => {
  it.each(['- one\n', '- [ ] one\n', '1. one\n'])('leaves %j as it was', async (markdown) => {
    const { instance, view } = await makeEditor(markdown)
    const { schema, doc } = view.state
    const empty = schema.nodes.bullet_list.create(null, [
      schema.nodes.list_item.create(null, schema.nodes.paragraph.create()),
    ])
    // The end of the outer item's content.
    view.dispatch(view.state.tr.insert(doc.content.size - 2, empty))
    const nodes = await reread(instance.getMarkdown())
    expect(nodes).not.toContain('heading')
    expect(nodes).toContain('"one"')
    expect(nodes.filter((name) => name.startsWith('list_item'))).toHaveLength(2)
    await instance.destroy()
  })
})

describe('Enter in a code block inside a task item', () => {
  it('stays in the code block', async () => {
    const { instance, view } = await makeEditor('- [ ] run this\n\n  ```\n  ls\n  ```\n')
    let end = 0
    view.state.doc.descendants((node, pos) => {
      if (node.type.name === 'code_block') end = pos + node.nodeSize - 1
    })
    view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, end)))
    view.someProp('handleKeyDown', (handle) =>
      handle(view, new KeyboardEvent('keydown', { key: 'Enter' })),
    )
    expect(instance.getMarkdown()).toContain('ls\n')
    let items = 0
    view.state.doc.descendants((node) => {
      if (node.type.name === 'list_item') items++
    })
    expect(items).toBe(1)
    await instance.destroy()
  })
})

describe('a list item that starts with another block (R9-F47)', () => {
  /** Loads `markdown`, edits its last paragraph so the list is written anew
   * after a change inside it, and returns what was saved and what it reads as. */
  async function saveEdited(markdown: string) {
    const first = await createMilkdown(document.createElement('div'), markdown)
    const view = first.editor.action((ctx) => ctx.get(editorViewCtx))
    let at = 0
    view.state.doc.descendants((node, pos) => {
      if (node.isText) at = pos + node.nodeSize
    })
    view.dispatch(view.state.tr.insertText('!', at))
    const saved = first.getMarkdown()
    const before = view.state.doc.toString()
    const second = await createMilkdown(document.createElement('div'), saved)
    const after = second.editor.action((ctx) => ctx.get(editorViewCtx)).state.doc.toString()
    await first.destroy()
    await second.destroy()
    return { saved, before, after }
  }

  for (const markdown of [
    '- ## head\n\n  para\n',
    '1. ## head\n\n   para\n',
    '> - ## head\n>\n>   para\n',
    '- ## head\n- two\n',
    '- > quoted\n\n  para\n',
    '- ```\n  code\n  ```\n\n  para\n',
    '- [ ] &#x20;\n\n  ## head\n\n  para\n',
    '- one\n- - sub\n',
  ]) {
    it(JSON.stringify(markdown), async () => {
      const { saved, before, after } = await saveEdited(markdown)
      expect(after).toBe(before)
      expect(saved).toBe(markdown.replace(/([a-z]+)(\n(?:>? *```)?)$/, '$1!$2'))
    })
  }
})
