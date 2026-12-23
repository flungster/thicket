import { describe, expect, it } from 'vitest'
import { createMilkdown } from './create'
import { editorViewCtx } from '../pm'
import { TextSelection } from '@milkdown/kit/prose/state'

async function makeEditor(markdown: string) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown)
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view }
}

type View = Awaited<ReturnType<typeof makeEditor>>['view']

/** Puts the caret after `text`. */
function caretAfter(view: View, text: string) {
  let pos = -1
  view.state.doc.descendants((node, at) => {
    const index = node.isText ? node.text!.indexOf(text) : -1
    if (index >= 0) pos = at + index + text.length
  })
  view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, pos)))
}

const press = (view: View, key: string) =>
  view.someProp('handleKeyDown', (handle) => handle(view, new KeyboardEvent('keydown', { key })))

describe('empty task item', () => {
  it('can be saved and read back', async () => {
    const { instance, view } = await makeEditor('- [ ] one\n\nkeep me\n')
    caretAfter(view, 'one')
    press(view, 'Enter')
    const saved = instance.getMarkdown()
    expect(saved).toContain('keep me')
    const again = await makeEditor(saved)
    const items: unknown[] = []
    again.view.state.doc.descendants((node) => {
      if (node.type.name === 'list_item') items.push([node.attrs.checked, node.textContent])
    })
    expect(items).toEqual([
      [false, 'one'],
      [false, ''],
    ])
    await again.instance.destroy()
    await instance.destroy()
  })
})

describe('wiki link in a table', () => {
  const id = '0190aaaa-bbbb-7ccc-8ddd-eeeeeeeeeeee'

  it.each([`[[P\\|${id}]]`, `![[P\\|${id}]]`, '[[Target\\|alias]]'])(
    'keeps %s in one cell',
    async (link) => {
      const { instance, view } = await makeEditor(`| a   | b |\n| --- | - |\n| ${link} | x |\n`)
      caretAfter(view, 'x')
      view.dispatch(view.state.tr.insertText('y'))
      const saved = instance.getMarkdown()
      expect(saved).toContain(link)
      expect(saved).toMatch(/\| xy +\|/)
      await instance.destroy()
    },
  )
})

describe('Enter in a task item with a menu open', () => {
  it('runs the slash command', async () => {
    const { instance, view } = await makeEditor('- [ ] item\n')
    caretAfter(view, 'item')
    view.dispatch(view.state.tr.insertText(' /link'))
    press(view, 'Enter')
    expect(view.state.doc.textContent).toBe('item [[')
    await instance.destroy()
  })
})
