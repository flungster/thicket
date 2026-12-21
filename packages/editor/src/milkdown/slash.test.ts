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
          'code',
          'divider',
          'table',
        ]),
      )
    } finally {
      await instance.destroy()
    }
  })
})
