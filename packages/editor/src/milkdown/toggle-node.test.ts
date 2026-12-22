/**
 * Toggle node tests (M3-T01, specs/markdown.md §3.4): `<details>` blocks
 * with a Markdown body become `thicket_toggle` nodes; edited toggles
 * serialize back to `<details>` syntax that parses to the same node.
 */
import { describe, it, expect } from 'vitest'
import { createMilkdown, type ThicketMilkdown } from './create'
import { editorViewCtx } from '../pm'

async function withEditor<T>(markdown: string, fn: (instance: ThicketMilkdown) => T): Promise<T> {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown)
  try {
    await new Promise((resolve) => setTimeout(resolve, 0))
    return fn(instance)
  } finally {
    await instance.destroy()
    root.remove()
  }
}

/** Attrs of every thicket_toggle in the document, in order. */
function toggles(instance: ThicketMilkdown): Array<Record<string, unknown>> {
  const found: Array<Record<string, unknown>> = []
  instance.editor.action((ctx) => {
    const view = ctx.get(editorViewCtx)
    view.state.doc.descendants((node) => {
      if (node.type.name === 'thicket_toggle') found.push({ ...node.attrs })
    })
  })
  return found
}

const DOC = [
  '<details>',
  '<summary>Click me</summary>',
  '',
  'Body markdown here.',
  '',
  '- and a list',
  '',
  '</details>',
  '',
  'Text after the toggle.',
  '',
].join('\n')

describe('thicket_toggle node', () => {
  it('merges details blocks with their Markdown body', async () => {
    await withEditor(DOC, (instance) => {
      expect(toggles(instance)).toEqual([{ summary: 'Click me' }])
      // The body blocks live inside the toggle node.
      instance.editor.action((ctx) => {
        const view = ctx.get(editorViewCtx)
        let blocks = 0
        view.state.doc.descendants((_node, _pos, parent) => {
          if (parent?.type.name === 'thicket_toggle') blocks += 1
        })
        expect(blocks).toBeGreaterThanOrEqual(2)
      })
    })
  })

  it('merges multiple top-level toggles independently', async () => {
    const md = [
      '<details>',
      '<summary>First</summary>',
      '',
      'One body.',
      '',
      '</details>',
      '',
      '<details>',
      '<summary>Second</summary>',
      '',
      'Two body.',
      '',
      '</details>',
      '',
    ].join('\n')
    await withEditor(md, (instance) => {
      expect(toggles(instance)).toEqual([{ summary: 'First' }, { summary: 'Second' }])
    })
  })

  it('leaves an unclosed details block alone', async () => {
    await withEditor('<details>\n<summary>Oops</summary>\n\nNo closing tag.\n', (instance) => {
      expect(toggles(instance)).toEqual([])
    })
  })

  it('serializes edited toggles back to details syntax that re-parses identically', async () => {
    await withEditor(DOC, (instance) => {
      let edited = false
      instance.editor.action((ctx) => {
        const view = ctx.get(editorViewCtx)
        view.state.doc.descendants((node, pos) => {
          if (edited || node.type.name !== 'thicket_toggle') return true
          edited = true
          const body = node.child(0)
          const bodyFrom = pos + 1
          view.dispatch(
            view.state.tr.replaceWith(
              bodyFrom + 1,
              bodyFrom + 1 + body.content.size,
              view.state.schema.text('Edited body.'),
            ),
          )
        })
      })
      expect(edited).toBe(true)

      const out = instance.getMarkdown()
      expect(out).toContain('<details>')
      expect(out).toContain('<summary>Click me</summary>')
      expect(out).toContain('Edited body.')
      expect(out).toContain('</details>')
      expect(out).toContain('Text after the toggle.')

      return withEditor(out, (reparse) => {
        expect(toggles(reparse)).toEqual([{ summary: 'Click me' }])
      })
    })
  })

  it('edits the summary through the node view', async () => {
    await withEditor(DOC, (instance) => {
      const input = document.querySelector<HTMLInputElement>('.thicket-toggle-summary input')
      expect(input?.value).toBe('Click me')
      input!.value = 'New summary'
      input!.dispatchEvent(new Event('input', { bubbles: true }))
      expect(toggles(instance)).toEqual([{ summary: 'New summary' }])
      expect(instance.getMarkdown()).toContain('<summary>New summary</summary>')
    })
  })
})
