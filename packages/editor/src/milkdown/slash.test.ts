/**
 * Slash menu tests (M1-T11a): trigger detection, filtering and that applying
 * an item converts the trigger paragraph into the chosen block.
 */
import { describe, it, expect } from 'vitest'
import { createMilkdown } from '../milkdown/create'
import { editorViewCtx } from '../pm'
import { slashKey, slashItems, filterSlashItems, applySlashItem } from '../milkdown/slash'
import { TextSelection } from '@milkdown/kit/prose/state'

async function makeEditor(markdown: string) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown)
  await new Promise((resolve) => setTimeout(resolve, 0))
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view }
}

describe('filterSlashItems', () => {
  const items = [
    { id: 'text', title: 'Text', keywords: ['paragraph'], run: () => true },
    { id: 'table', title: 'Table', keywords: ['grid'], run: () => true },
  ]

  it('returns all items for an empty query', () => {
    expect(filterSlashItems(items, '')).toHaveLength(2)
  })

  it('filters by title substring', () => {
    expect(filterSlashItems(items, 'tab')).toEqual([items[1]])
  })

  it('filters by keyword', () => {
    expect(filterSlashItems(items, 'para')).toEqual([items[0]])
  })
})

describe('slash menu in the editor', () => {
  it('opens on "/" and closes when the trigger is removed', async () => {
    const { instance, view } = await makeEditor('')
    try {
      // Type "/" as the first character.
      const at = view.state.selection.from
      const tr = view.state.tr.insertText('/')
      view.dispatch(tr.setSelection(TextSelection.near(tr.doc.resolve(at + 1), 1)))
      const open = slashKey.getState(view.state)
      expect(open?.open).toBe(true)
      expect(open?.query).toBe('')

      // Delete the slash: menu closes.
      view.dispatch(view.state.tr.delete(at, at + 1))
      const closed = slashKey.getState(view.state)
      expect(closed?.open).toBe(false)
    } finally {
      await instance.destroy()
    }
  })

  it('leaves out Code block where it cannot run (Q-044)', async () => {
    for (const [start, offered] of [
      ['words\n', true],
      ['- words\n', false],
      ['> words\n', false],
    ] as const) {
      const { instance, view } = await makeEditor(start)
      try {
        const end = TextSelection.atEnd(view.state.doc)
        view.dispatch(view.state.tr.setSelection(end).insertText(' /'))
        const menu = view.dom.parentElement!.querySelector('.thicket-slash-menu')!
        const titles = Array.from(menu.children, (row) => row.textContent)
        expect(titles).toContain('Heading 1')
        // Quote does nothing inside a quote, so it is left out there (R9-F44).
        expect(titles.includes('Quote'), start).toBe(!start.startsWith('>'))
        expect(titles.includes('Code block'), start).toBe(offered)
      } finally {
        await instance.destroy()
      }
    }
  })

  it('offers nothing that cannot run, such as a table in a table cell (R9-F44)', async () => {
    const { instance, view } = await makeEditor('| h |\n| - |\n| words |\n')
    try {
      let end = 0
      view.state.doc.descendants((node, pos) => {
        if (node.isText && node.text === 'words') end = pos + node.nodeSize
      })
      const tr = view.state.tr.setSelection(TextSelection.create(view.state.doc, end))
      view.dispatch(tr.insertText(' /'))
      const menu = view.dom.parentElement!.querySelector('.thicket-slash-menu')!
      const titles = Array.from(menu.children, (row) => row.textContent)
      expect(titles).toEqual(['Link to page'])
    } finally {
      await instance.destroy()
    }
  })

  it('applying Heading 1 replaces the trigger paragraph', async () => {
    const { instance, view } = await makeEditor('')
    try {
      const at = view.state.selection.from
      const tr = view.state.tr.insertText('/head')
      view.dispatch(tr.setSelection(TextSelection.near(tr.doc.resolve(at + 5), 1)))
      const state = slashKey.getState(view.state)
      expect(state?.open).toBe(true)
      expect(state?.query).toBe('head')

      const schema = view.state.schema
      const items = slashItems(schema)
      const filtered = filterSlashItems(items, state!.query)
      applySlashItem(view, state!, filtered)

      const markdown = instance.getMarkdown()
      expect(markdown.trim()).toBe('#')
      // The trigger text is gone, and the block is a heading.
      expect(instance.getMarkdown()).not.toContain('/head')
    } finally {
      await instance.destroy()
    }
  })

  it('Callout inserts a NOTE callout block (M3-T01)', async () => {
    const { instance, view } = await makeEditor('')
    try {
      const at = view.state.selection.from
      const tr = view.state.tr.insertText('/call')
      view.dispatch(tr.setSelection(TextSelection.near(tr.doc.resolve(at + 5), 1)))
      const state = slashKey.getState(view.state)
      expect(state?.open).toBe(true)

      const items = slashItems(view.state.schema)
      applySlashItem(view, state!, filterSlashItems(items, state!.query))

      const markdown = instance.getMarkdown()
      expect(markdown).toContain('> [!NOTE]')
      expect(markdown).not.toContain('/call')
    } finally {
      await instance.destroy()
    }
  })

  it('Toggle inserts a details block with a summary (M3-T01)', async () => {
    const { instance, view } = await makeEditor('')
    try {
      const at = view.state.selection.from
      const tr = view.state.tr.insertText('/tog')
      view.dispatch(tr.setSelection(TextSelection.near(tr.doc.resolve(at + 4), 1)))
      const state = slashKey.getState(view.state)
      expect(state?.open).toBe(true)

      const items = slashItems(view.state.schema)
      applySlashItem(view, state!, filterSlashItems(items, state!.query))

      const markdown = instance.getMarkdown()
      expect(markdown).toContain('<details>')
      expect(markdown).toContain('Toggle')
      expect(markdown).not.toContain('/tog')
    } finally {
      await instance.destroy()
    }
  })

  it('Link to page inserts "[[" to open the autocomplete (M3-T01, Q-012)', async () => {
    const { instance, view } = await makeEditor('')
    try {
      const at = view.state.selection.from
      const tr = view.state.tr.insertText('/link')
      view.dispatch(tr.setSelection(TextSelection.near(tr.doc.resolve(at + 5), 1)))
      const state = slashKey.getState(view.state)
      expect(state?.open).toBe(true)

      const items = slashItems(view.state.schema)
      applySlashItem(view, state!, filterSlashItems(items, state!.query))

      // The trigger text matters to the editor, not the serialization: the
      // document text is "[[" (markdown escapes "[" as "\[" on output).
      expect(view.state.doc.textContent).toContain('[[')
      expect(instance.getMarkdown()).not.toContain('/link')
    } finally {
      await instance.destroy()
    }
  })

  it('exposes the M1 item set from the GFM schema', async () => {
    const { instance, view } = await makeEditor('')
    try {
      const ids = slashItems(view.state.schema).map((item) => item.id)
      expect(ids).toEqual(
        expect.arrayContaining([
          'text',
          'heading1',
          'heading2',
          'heading3',
          'bulletList',
          'orderedList',
          'quote',
          'codeBlock',
          'divider',
          'table',
          // M3 items (FE§6).
          'callout',
          'toggle',
          'linkToPage',
        ]),
      )
    } finally {
      await instance.destroy()
    }
  })
})
