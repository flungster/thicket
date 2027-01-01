/**
 * Block action tests (V1.1-T10a): every action in the list runs from
 * several starting kinds, on one block and on a selection, and an action
 * leaves the blocks it does not cover byte-identical.
 */
import { describe, it, expect } from 'vitest'
import { createMilkdown } from '../milkdown/create'
import { editorViewCtx } from '../pm'
import {
  blockActions,
  runBlockAction,
  selectedBlocks,
  BLOCK_ACTION_META,
  TEXT_ACTION_META,
} from '../milkdown/actions'
import type { BlockAction } from '../milkdown/actions'
import { slashItems } from '../milkdown/slash'
import { TextSelection } from '@milkdown/kit/prose/state'

const MD = [
  '# Title',
  '',
  'First paragraph stays untouched.',
  '',
  '- item one',
  '- item two',
  '',
  'Final paragraph stays untouched.',
  '',
].join('\n')

async function makeEditor(markdown: string) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown)
  await new Promise((resolve) => setTimeout(resolve, 0))
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view }
}

function actions(view: { state: { schema: import('@milkdown/kit/prose/model').Schema } }) {
  return blockActions(view.state.schema)
}

function run(view: Awaited<ReturnType<typeof makeEditor>>['view'], id: string) {
  return runBlockAction(actions(view), view, id)
}

function markdown(view: Awaited<ReturnType<typeof makeEditor>>['view']): string {
  // Round-trip through the serializer via a fresh document load is heavier
  // than reading the doc; the tests assert on doc structure + text instead.
  return JSON.stringify(view.state.doc.toJSON())
}

/** Selects the top-level blocks at `from`..`to` (indices into doc.child). */
function selectBlocks(
  view: Awaited<ReturnType<typeof makeEditor>>['view'],
  from: number,
  to: number,
) {
  const doc = view.state.doc
  let start = 0
  for (let k = 0; k < from; k++) start += doc.child(k).nodeSize
  let end = start
  for (let k = from; k <= to; k++) end += doc.child(k).nodeSize
  view.dispatch(view.state.tr.setSelection(TextSelection.create(doc, start, end)))
}

describe('the exported block action metadata (V1.1-T10b)', () => {
  it('lists the same ids and labels the runnable list, in order', async () => {
    const { instance, view } = await makeEditor('')
    try {
      expect(BLOCK_ACTION_META.map((meta) => meta.id)).toEqual(
        actions(view).map((action: BlockAction) => action.id),
      )
      expect(BLOCK_ACTION_META.map((meta) => meta.label)).toEqual(
        actions(view).map((action: BlockAction) => action.label),
      )
      for (const meta of BLOCK_ACTION_META) {
        expect(Object.keys(meta).sort()).toEqual(
          meta.shortcut !== undefined ? ['id', 'label', 'shortcut'] : ['id', 'label'],
        )
      }
    } finally {
      await instance.destroy()
    }
  })

  it('runs a block action by id through the instance', async () => {
    const { instance } = await makeEditor('Plain start.\n')
    try {
      instance.run('heading2')
      expect(instance.getMarkdown()).toContain('## Plain start.')
      instance.run('duplicate')
      expect(instance.getMarkdown()).toContain('## Plain start.\n\n## Plain start.')
      // An unknown id changes nothing.
      instance.run('nope')
      expect(instance.getMarkdown().split('## Plain start.').length - 1).toBe(2)
    } finally {
      await instance.destroy()
    }
  })

  it('the slash menu and the action list share the eleven kinds', async () => {
    const { instance, view } = await makeEditor('')
    try {
      const schema = view.state.schema
      const slashIds = slashItems(schema).map((item) => item.id)
      const kinds = BLOCK_ACTION_META.filter(
        (meta) => !['duplicate', 'moveUp', 'moveDown', 'delete'].includes(meta.id),
      ).map((meta) => meta.id)
      expect(kinds).toHaveLength(11)
      for (const id of kinds) expect(slashIds).toContain(id)
    } finally {
      await instance.destroy()
    }
  })
})

describe('the block action list', () => {
  it('lists the FE§8.3 Block actions in order', async () => {
    const { instance, view } = await makeEditor('')
    try {
      expect(actions(view).map((action: BlockAction) => action.id)).toEqual([
        'text',
        'heading1',
        'heading2',
        'heading3',
        'bulletList',
        'orderedList',
        'taskList',
        'quote',
        'callout',
        'toggle',
        'codeBlock',
        'duplicate',
        'moveUp',
        'moveDown',
        'delete',
      ])
      for (const action of actions(view)) {
        expect(action.label).toBeTruthy()
      }
    } finally {
      await instance.destroy()
    }
  })

  it('an unknown id runs nothing', async () => {
    const { instance, view } = await makeEditor('One.\n')
    try {
      expect(runBlockAction(actions(view), view, 'nope')).toBe(false)
      expect(view.state.doc.childCount).toBe(1)
    } finally {
      await instance.destroy()
    }
  })
})

/** Every row of the R9-F03 conversion table, asserting structure. */
describe('turn into kinds (R9-F03)', () => {
  const topNames = (view: Awaited<ReturnType<typeof makeEditor>>['view']) =>
    Array.from({ length: view.state.doc.childCount }, (_, i) => view.state.doc.child(i).type.name)

  const topTexts = (view: Awaited<ReturnType<typeof makeEditor>>['view']) =>
    Array.from(
      { length: view.state.doc.childCount },
      (_, i) => view.state.doc.child(i).textContent ?? '',
    )

  it('a list turned into another kind keeps items, nesting and marks', async () => {
    const start = ['- one **bold**\n  - nested\n- two\n'].join('')
    const { instance, view } = await makeEditor(start)
    try {
      expect(run(view, 'orderedList')).toBe(true)
      // One ordered list at the top; both items in order, nested list inside.
      expect(topNames(view)).toEqual(['ordered_list'])
      const list = view.state.doc.child(0) as import('@milkdown/kit/prose/model').Node
      expect(list.childCount).toBe(2)
      // The marks survive on the copied items; numbering is the ordered kind.
      expect(instance.getMarkdown()).toContain('1.')
      expect(instance.getMarkdown()).toContain('one **bold**')
      let hasNestedList = false
      list.child(0).forEach((node) => {
        if (node.type.name === 'ordered_list') hasNestedList = true // changed with it (R9-F34)
      })
      expect(hasNestedList).toBe(true) // the nested list survives inside item one
    } finally {
      await instance.destroy()
    }
  })

  it('a to-do list turned into bullets unchecks every item', async () => {
    const { instance, view } = await makeEditor('- [ ] open\n- [x] done\n')
    try {
      expect(run(view, 'bulletList')).toBe(true)
      const json = markdown(view)
      expect(json).not.toContain('"checked":true')
      expect(instance.getMarkdown()).toBe('- open\n- done\n')
    } finally {
      await instance.destroy()
    }
  })

  it('a to-do list turned into a to-do keeps the checked items', async () => {
    const { instance, view } = await makeEditor('- [ ] open\n- [x] done\n')
    try {
      expect(run(view, 'taskList')).toBe(true)
      const json = markdown(view)
      expect(json).toContain('"checked":true')
      expect(instance.getMarkdown()).toBe('- [ ] open\n- [x] done\n')
    } finally {
      await instance.destroy()
    }
  })

  it('a list turned into Text flattens to one block per item paragraph', async () => {
    const start = ['- one\n  - nested\n- two\n'].join('')
    for (const id of ['text', 'heading2']) {
      const { instance, view } = await makeEditor(start)
      try {
        expect(run(view, id)).toBe(true)
        // Three top-level blocks in document order: one, nested, two.
        expect(view.state.doc.childCount).toBe(3)
        const names = topNames(view)
        expect(names.every((name) => name === (id === 'text' ? 'paragraph' : 'heading'))).toBe(true)
        expect(topTexts(view)).toEqual(['one', 'nested', 'two'])
      } finally {
        await instance.destroy()
      }
    }
  })

  it('a list turned into a container is wrapped unchanged', async () => {
    const start = ['- one\n- two\n'].join('')
    for (const id of ['quote', 'callout', 'toggle']) {
      const expected = {
        quote: 'blockquote',
        callout: 'thicket_callout',
        toggle: 'thicket_toggle',
      }[id]
      const { instance, view } = await makeEditor(start)
      try {
        expect(run(view, id)).toBe(true)
        // One container at the top; the list sits inside it untouched.
        expect(topNames(view)).toEqual([expected])
        const wrapper = view.state.doc.child(0) as import('@milkdown/kit/prose/model').Node
        expect(wrapper.childCount).toBe(1)
        expect(
          (wrapper.content.firstChild as import('@milkdown/kit/prose/model').Node).type.name,
        ).toBe('bullet_list')
        expect(instance.getMarkdown()).toContain('- one')
      } finally {
        await instance.destroy()
      }
    }
  })

  it('a quote turned into Text unwraps to its children', async () => {
    const { instance, view } = await makeEditor('> quoted words\n')
    try {
      expect(run(view, 'text')).toBe(true)
      expect(topNames(view)).toEqual(['paragraph'])
      expect(view.state.doc.child(0).textContent).toBe('quoted words')
    } finally {
      await instance.destroy()
    }
  })

  it('a toggle turned into Text makes its summary the first block', async () => {
    const start = [
      '<details>',
      '<summary>The summary</summary>',
      '',
      'Body text.',
      '</details>',
      '',
    ].join('\n')
    const { instance, view } = await makeEditor(start)
    try {
      expect(run(view, 'text')).toBe(true)
      // Summary first, then the body — both plain paragraphs now.
      expect(topNames(view)).toEqual(['paragraph', 'paragraph'])
      expect(topTexts(view)[0]).toBe('The summary')
      expect(instance.getMarkdown()).not.toContain('<details>')
    } finally {
      await instance.destroy()
    }
  })

  it('a container turned into another kind replaces the wrapper, not nests', async () => {
    const start = [
      '<details>',
      '<summary>The summary</summary>',
      '',
      'Body text.',
      '</details>',
      '',
    ].join('\n')
    const { instance, view } = await makeEditor(start)
    try {
      expect(run(view, 'quote')).toBe(true)
      // One blockquote at the top; no toggle remains inside it.
      expect(topNames(view)).toEqual(['blockquote'])
      const wrapper = view.state.doc.child(0) as import('@milkdown/kit/prose/model').Node
      expect(wrapper.childCount).toBe(2) // the summary paragraph + the body
      const names = Array.from({ length: wrapper.childCount }, (_, i) => wrapper.child(i).type.name)
      expect(names.every((name) => name === 'paragraph')).toBe(true)
    } finally {
      await instance.destroy()
    }
  })

  it('a container turned into a list makes one item per child block', async () => {
    const start = [
      '<details>',
      '<summary>The summary</summary>',
      '',
      'Body text.',
      '</details>',
      '',
    ].join('\n')
    const { instance, view } = await makeEditor(start)
    try {
      expect(run(view, 'bulletList')).toBe(true)
      // Summary first item, then the child block.
      expect(topNames(view)).toEqual(['bullet_list'])
      const list = view.state.doc.child(0) as import('@milkdown/kit/prose/model').Node
      expect(list.childCount).toBe(2)
      expect(
        (list.content.firstChild as import('@milkdown/kit/prose/model').Node).textContent,
      ).toBe('The summary')
    } finally {
      await instance.destroy()
    }
  })

  it('a code block turned into Text keeps its lines as hard breaks', async () => {
    const start = ['```js', 'line one', 'line two', '```'].join('\n')
    const { instance, view } = await makeEditor(start)
    try {
      expect(run(view, 'text')).toBe(true)
      // One block; the lines are joined by hard break nodes.
      expect(view.state.doc.childCount).toBe(1)
      const block = view.state.doc.child(0) as import('@milkdown/kit/prose/model').Node
      expect(block.type.name).toBe('paragraph')
      const names: string[] = []
      block.forEach((child) => {
        if (child.isText) names.push('text')
        else names.push(child.type.name)
      })
      expect(names[0]).toBe('text')
      expect(names.includes('hardbreak')).toBe(true)
      expect(block.textContent).toContain('line one')
      expect(block.textContent).toContain('line two')
    } finally {
      await instance.destroy()
    }
  })

  it('a code block turned into a list makes one item per line', async () => {
    const start = ['```js', 'line one', '', 'line two', '```'].join('\n')
    const { instance, view } = await makeEditor(start)
    try {
      expect(run(view, 'bulletList')).toBe(true)
      expect(topNames(view)).toEqual(['bullet_list'])
      const list = view.state.doc.child(0) as import('@milkdown/kit/prose/model').Node
      expect(list.childCount).toBe(3) // one, empty line, two — one item each
      expect(list.textContent).toContain('line one')
    } finally {
      await instance.destroy()
    }
  })

  it('a paragraph with an image turned into Code keeps the Markdown source', async () => {
    const start = ['![alt text](img.png)', '', 'See [the docs](https://docs.example).', ''].join(
      '\n',
    )
    const { instance, view } = await makeEditor(start)
    try {
      selectBlocks(view, 0, 1) // both blocks: image paragraph + link paragraph
      expect(run(view, 'codeBlock')).toBe(true)
      const texts = topTexts(view).map((text) => text ?? '')
      expect(texts[0]).toBe('![alt text](img.png)')
      // The link is kept as its Markdown source, not dropped.
      expect(texts[1]).toContain('[the docs](https://docs.example)')
    } finally {
      await instance.destroy()
    }
  })

  it('a plain paragraph turned into Code keeps its text', async () => {
    const { instance, view } = await makeEditor('plain words\n')
    try {
      expect(run(view, 'codeBlock')).toBe(true)
      expect(topNames(view)).toEqual(['code_block'])
      expect(instance.getMarkdown()).toContain('plain words')
    } finally {
      await instance.destroy()
    }
  })

  it('declines a caret inside a table for every kind', async () => {
    const start = ['| A | B |', '| --- | --- |', '| cell words | two |'].join('\n')
    const { instance, view } = await makeEditor(start)
    try {
      // Move the caret into the table cell's text.
      const doc = view.state.doc
      let pos = -1
      doc.descendants((node, offset) => {
        if (pos === -1 && node.isText && String(node.text).includes('cell words')) pos = offset + 1
        return true
      })
      expect(pos).toBeGreaterThan(-1) // the cell text is in the document
      view.dispatch(view.state.tr.setSelection(TextSelection.create(doc, pos)))
      const before = instance.getMarkdown()
      for (const id of ['text', 'heading1', 'bulletList', 'quote', 'codeBlock']) {
        expect(run(view, id), `${id} must decline in a table`).toBe(false)
      }
      expect(instance.getMarkdown()).toBe(before) // nothing changed
    } finally {
      await instance.destroy()
    }
  })

  it('declines an image block for every kind except Code', async () => {
    const start = '![alt text](img.png)\n'
    for (const id of ['text', 'heading1', 'bulletList', 'quote']) {
      const { instance, view } = await makeEditor(start)
      try {
        expect(run(view, id), `${id} must decline an image block`).toBe(false)
        expect(instance.getMarkdown()).toContain('![alt text](img.png)') // untouched
      } finally {
        await instance.destroy()
      }
    }
  })

  it('a selection covering several blocks turns every one (V1.1-T20)', async () => {
    // Four blocks: heading, paragraph, list, paragraph. Select the first two
    // and turn them into one toggle: both are inside it, nothing left behind.
    const start = [
      '# Title',
      '',
      'First paragraph stays untouched.',
      '',
      '- item one',
      '',
      'Final paragraph stays untouched.',
    ].join('\n')
    const { instance, view } = await makeEditor(start)
    try {
      selectBlocks(view, 0, 1) // heading + paragraph
      expect(run(view, 'toggle')).toBe(true)
      expect(topNames(view)).toEqual(['thicket_toggle', 'bullet_list', 'paragraph'])
      const wrapper = view.state.doc.child(0) as import('@milkdown/kit/prose/model').Node
      expect(wrapper.childCount).toBe(2) // the heading and the paragraph, wrapped together
    } finally {
      await instance.destroy()
    }

    // And a multi-block list target: every covered block becomes an item.
    const second = await makeEditor(start)
    try {
      selectBlocks(second.view, 1, 2) // paragraph + list
      expect(run(second.view, 'orderedList')).toBe(true)
      const names = topNames(second.view)
      expect(names).toEqual(['heading', 'ordered_list', 'paragraph'])
      const list = second.view.state.doc.child(1) as import('@milkdown/kit/prose/model').Node
      // The paragraph becomes an item; the list's items join it in order.
      expect(list.childCount).toBe(2) // "First paragraph..." + "item one"
      expect(list.textContent).toContain('First paragraph')
    } finally {
      await second.instance.destroy()
    }
  })

  it('keeps the block text when converting', async () => {
    const { instance, view } = await makeEditor('Keep this words.\n')
    try {
      expect(run(view, 'heading2')).toBe(true)
      expect(markdown(view)).toContain('Keep this words.')
    } finally {
      await instance.destroy()
    }
  })

  // The original weak assertions (F18): plain starts still convert.
  const plainStarts: Array<[string, string]> = [
    ['# Heading start.\n', 'heading2'],
    ['Plain start.\n', 'bulletList'],
    ['> Quoted start.\n', 'callout'],
  ]
  for (const [start, id] of plainStarts) {
    it(`${id} still converts a simple "${start.split('\n')[0]}"`, async () => {
      const { instance, view } = await makeEditor(start)
      try {
        expect(run(view, id)).toBe(true)
      } finally {
        await instance.destroy()
      }
    })
  }
})

describe('duplicate, move and delete', () => {
  it('duplicates the block under the caret', async () => {
    const { instance, view } = await makeEditor('One.\n\nTwo.\n')
    try {
      expect(run(view, 'duplicate')).toBe(true)
      expect(view.state.doc.childCount).toBe(3)
      const texts = Array.from(
        { length: view.state.doc.childCount },
        (_, i) => view.state.doc.child(i).textContent,
      )
      expect(texts).toEqual(['One.', 'One.', 'Two.'])
    } finally {
      await instance.destroy()
    }
  })

  it('moves a block up and back down', async () => {
    const { instance, view } = await makeEditor('One.\n\nTwo.\n')
    try {
      // Caret starts in the first block.
      expect(run(view, 'moveDown')).toBe(true)
      expect(view.state.doc.child(0).textContent).toBe('Two.')
      // Select the block that is now first again and move it back up.
      selectBlocks(view, 1, 1)
      expect(run(view, 'moveUp')).toBe(true)
      expect(view.state.doc.child(0).textContent).toBe('One.')
    } finally {
      await instance.destroy()
    }
  })

  it('refuses to move at the document edge', async () => {
    const { instance, view } = await makeEditor('One.\n')
    try {
      expect(run(view, 'moveUp')).toBe(false)
      expect(run(view, 'moveDown')).toBe(false)
    } finally {
      await instance.destroy()
    }
  })

  it('deletes the block under the caret', async () => {
    const { instance, view } = await makeEditor('One.\n\nTwo.\n')
    try {
      expect(run(view, 'delete')).toBe(true)
      expect(view.state.doc.childCount).toBe(1)
      expect(view.state.doc.child(0).textContent).toBe('Two.')
    } finally {
      await instance.destroy()
    }
  })

  it('deleting the last block keeps an empty paragraph', async () => {
    const { instance, view } = await makeEditor('Only.\n')
    try {
      expect(run(view, 'delete')).toBe(true)
      expect(view.state.doc.childCount).toBe(1)
      expect(view.state.doc.child(0).type.name).toBe('paragraph')
    } finally {
      await instance.destroy()
    }
  })
})

describe('actions on a block selection', () => {
  // MD parses to four top-level blocks: 0 heading, 1 paragraph, 2 bullet
  // list, 3 paragraph.

  it('duplicates every covered block', async () => {
    const { instance, view } = await makeEditor(MD)
    try {
      selectBlocks(view, 2, 3) // the list and the final paragraph
      expect(run(view, 'duplicate')).toBe(true)
      expect(view.state.doc.childCount).toBe(6)
      expect(view.state.doc.child(4).type.name).toBe('bullet_list')
      expect(view.state.doc.child(5).textContent).toContain('Final paragraph')
    } finally {
      await instance.destroy()
    }
  })

  it('moves a selection of blocks down as one', async () => {
    const { instance, view } = await makeEditor(MD)
    try {
      selectBlocks(view, 1, 2) // the paragraph and the list
      expect(run(view, 'moveDown')).toBe(true)
      // They land after the block that followed them (the final paragraph).
      const names = Array.from(
        { length: view.state.doc.childCount },
        (_, i) => view.state.doc.child(i).type.name,
      )
      expect(names).toEqual(['heading', 'paragraph', 'paragraph', 'bullet_list'])
      expect(view.state.doc.child(3).textContent).toContain('item one')
    } finally {
      await instance.destroy()
    }
  })

  it('deletes every covered block', async () => {
    const { instance, view } = await makeEditor(MD)
    try {
      selectBlocks(view, 1, 2)
      expect(run(view, 'delete')).toBe(true)
      const texts = Array.from(
        { length: view.state.doc.childCount },
        (_, i) => view.state.doc.child(i).textContent,
      )
      expect(texts.some((text) => text.includes('First paragraph'))).toBe(false)
      expect(view.state.doc.childCount).toBe(2)
      expect(texts[1]).toContain('Final paragraph')
    } finally {
      await instance.destroy()
    }
  })

  it('selectedBlocks snaps a caret to its top-level block', async () => {
    const { instance, view } = await makeEditor(MD)
    try {
      const doc = view.state.doc
      let start = 0
      for (let k = 0; k < 2; k++) start += doc.child(k).nodeSize
      const pos = start + doc.child(2).nodeSize / 2
      view.dispatch(view.state.tr.setSelection(TextSelection.create(doc, pos)))
      const { indices } = selectedBlocks(view.state)
      expect(indices).toEqual([2])
    } finally {
      await instance.destroy()
    }
  })
})

describe('untouched blocks stay byte-identical', () => {
  it('a corpus-style document survives an action except the target block', async () => {
    const { instance, view } = await makeEditor(MD)
    try {
      expect(instance.getMarkdown()).toBe(MD)
      // Select the list block and turn it into a quote.
      selectBlocks(view, 2, 2)
      expect(run(view, 'quote')).toBe(true)
      const after = instance.getMarkdown()
      expect(after).toContain('# Title')
      expect(after).toContain('First paragraph stays untouched.')
      expect(after).toContain('Final paragraph stays untouched.')
      expect(after).toContain('item one')
    } finally {
      await instance.destroy()
    }
  })

  it('moving a block leaves all other blocks untouched', async () => {
    const { instance, view } = await makeEditor(MD)
    try {
      selectBlocks(view, 1, 1) // the first paragraph
      expect(run(view, 'moveDown')).toBe(true)
      const after = instance.getMarkdown()
      expect(after).toContain('# Title')
      expect(after).toContain('- item one')
      expect(after).toContain('- item two')
      expect(after).toContain('Final paragraph stays untouched.')
      expect(after.indexOf('First paragraph stays untouched.')).toBeGreaterThan(
        after.indexOf('- item two'),
      )
    } finally {
      await instance.destroy()
    }
  })
})

describe('the text action list (V1.1-T12)', () => {
  /** Selects the doc range `from`..`to` inside one paragraph. */
  function select(view: Awaited<ReturnType<typeof makeEditor>>['view'], from: number, to: number) {
    view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, from, to)))
  }

  it('lists the four marks with their labels', async () => {
    const { instance } = await makeEditor('')
    try {
      expect(TEXT_ACTION_META.map((meta) => meta.id)).toEqual([
        'bold',
        'italic',
        'strikethrough',
        'inlineCode',
      ])
      expect(TEXT_ACTION_META.map((meta) => meta.label)).toEqual([
        'Bold',
        'Italic',
        'Strikethrough',
        'Inline code',
      ])
      // The marks stay out of the Block menu's list.
      for (const meta of TEXT_ACTION_META) {
        expect(BLOCK_ACTION_META.some((block) => block.id === meta.id)).toBe(false)
      }
    } finally {
      await instance.destroy()
    }
  })

  it('bold puts on and takes off a mark', async () => {
    const { instance, view } = await makeEditor('Bold this.\n')
    try {
      select(view, 1, 5) // "Bold"
      instance.run('bold')
      expect(instance.getMarkdown()).toContain('**Bold** this.')
      // The selection survives the action, so a second run takes it off.
      instance.run('bold')
      expect(instance.getMarkdown()).toContain('Bold this.')
      expect(instance.getMarkdown()).not.toContain('**')
    } finally {
      await instance.destroy()
    }
  })

  it('italic, strikethrough and inline code mark their selection', async () => {
    const { instance, view } = await makeEditor('one two three\n')
    try {
      select(view, 5, 8) // "two"
      instance.run('italic')
      expect(instance.getMarkdown()).toContain('*two*')
      select(view, 9, 14) // "three"
      instance.run('strikethrough')
      expect(instance.getMarkdown()).toContain('~~three~~')
      select(view, 1, 4) // "one"
      instance.run('inlineCode')
      expect(instance.getMarkdown()).toContain('`one`')
    } finally {
      await instance.destroy()
    }
  })

  it('a collapsed selection declines every mark', async () => {
    const { instance } = await makeEditor('Plain.\n')
    try {
      for (const id of ['bold', 'italic', 'strikethrough', 'inlineCode']) {
        instance.run(id)
      }
      expect(instance.getMarkdown()).toBe('Plain.\n')
    } finally {
      await instance.destroy()
    }
  })
})
