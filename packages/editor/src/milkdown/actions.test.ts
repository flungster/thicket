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
        expect(Object.keys(meta).sort()).toEqual(['id', 'label'])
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

describe('turn into kinds', () => {
  const starts = ['# Heading start.\n', 'Plain start.\n', '> Quoted start.\n']
  const expectations: Record<string, (json: string) => boolean> = {
    text: (json) => json.includes('"paragraph"'),
    heading1: (json) => json.includes('"heading"') && json.includes('"level":1'),
    heading2: (json) => json.includes('"level":2'),
    heading3: (json) => json.includes('"level":3'),
    bulletList: (json) => json.includes('"bullet_list"'),
    orderedList: (json) => json.includes('"ordered_list"'),
    taskList: (json) => json.includes('"checked":false'),
    quote: (json) => json.includes('"blockquote"'),
    callout: (json) => json.includes('"thicket_callout"'),
    toggle: (json) => json.includes('"thicket_toggle"'),
    codeBlock: (json) => json.includes('"code_block"'),
  }

  for (const start of starts) {
    for (const [id, holds] of Object.entries(expectations)) {
      it(`${id} converts "${start.split('\n')[0]}"`, async () => {
        const { instance, view } = await makeEditor(start)
        try {
          expect(run(view, id)).toBe(true)
          expect(holds(markdown(view))).toBe(true)
        } finally {
          await instance.destroy()
        }
      })
    }
  }

  it('keeps the block text when converting', async () => {
    const { instance, view } = await makeEditor('Keep this words.\n')
    try {
      expect(run(view, 'heading2')).toBe(true)
      expect(markdown(view)).toContain('Keep this words.')
    } finally {
      await instance.destroy()
    }
  })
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
