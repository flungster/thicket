/**
 * Scripted-edit round-trip test (M0-T12 pass criterion 2): editing one block
 * via a ProseMirror transaction must change only that block in the
 * serialized Markdown.
 */
import { describe, it, expect } from 'vitest'
import { createMilkdown } from '../milkdown/create'
import { editorViewCtx } from '../pm'

const DOC = [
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

describe('scripted edit changes only the edited block', () => {
  it('replaces list item text without touching other blocks', async () => {
    const root = document.createElement('div')
    document.body.appendChild(root)
    const instance = await createMilkdown(root, DOC)
    try {
      await new Promise((resolve) => setTimeout(resolve, 0))
      expect(instance.getMarkdown()).toBe(DOC)

      // Replace "item two" with "item two edited" inside its list item.
      instance.editor.action((ctx) => {
        const view = ctx.get(editorViewCtx)
        const doc = view.state.doc
        let found: { to: number } | null = null
        doc.descendants((node, pos) => {
          if (found === null && node.isText && node.text === 'item two') {
            found = { to: pos + node.text.length }
          }
        })
        expect(found).not.toBeNull()
        view.dispatch(view.state.tr.insertText(' edited', found!.to))
      })

      await new Promise((resolve) => setTimeout(resolve, 0))
      const after = instance.getMarkdown()

      const before = DOC.split('\n')
      const afterLines = after.split('\n')
      const changed = afterLines.filter((line, i) => line !== before[i])

      // Exactly one line changed: the edited list item, in place.
      expect(after).toContain('- item one')
      expect(after).toContain('# Title')
      expect(changed).toContain('- item two edited')
      expect(changed).toHaveLength(1)
    } finally {
      await instance.destroy()
      root.remove()
    }
  })
})
