/** Empty paragraphs must not be saved as raw HTML (markdown.md §1). */
import { describe, expect, it } from 'vitest'
import { createMilkdown } from './create'
import { editorViewCtx } from '../pm'

async function makeEditor(markdown: string) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown)
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view }
}

const emptyParagraph = (view: Awaited<ReturnType<typeof makeEditor>>['view']) =>
  view.state.schema.nodes.paragraph.create()

describe('empty paragraphs', () => {
  it.each(['one\n\ntwo\n', '- item\n', '> quote\n', '| a |\n| - |\n|   |\n'])(
    'adds no HTML to %j',
    async (markdown) => {
      const { instance, view } = await makeEditor(markdown)
      const end = view.state.doc.content.size
      view.dispatch(view.state.tr.insert(end, [emptyParagraph(view), emptyParagraph(view)]))
      view.dispatch(view.state.tr.insert(0, emptyParagraph(view)))
      expect(instance.getMarkdown()).not.toContain('<br')
      await instance.destroy()
    },
  )

  it('keeps the text around them', async () => {
    const { instance, view } = await makeEditor('one\n\ntwo\n')
    view.dispatch(view.state.tr.insert(5, emptyParagraph(view)))
    expect(instance.getMarkdown().split(/\n+/)).toEqual(['one', 'two', ''])
    await instance.destroy()
  })

  it('reads the <br /> lines saved earlier as empty lines', async () => {
    const { instance, view } = await makeEditor('one\n\n<br />\n\ntwo\n')
    expect(view.state.doc.textContent).toBe('onetwo')
    await instance.destroy()
  })
})
