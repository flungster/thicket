/**
 * Callout node tests (M3-T01, specs/markdown.md §3.3): GitHub alert
 * blockquotes become `thicket_callout` nodes carrying the raw marker, the
 * normalized render type and the optional inline title. Edited callouts must
 * serialize back to `> [!TYPE]` markdown that parses to the same node.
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

/** Attrs of every thicket_callout in the document, in order. */
function callouts(instance: ThicketMilkdown): Array<Record<string, unknown>> {
  const found: Array<Record<string, unknown>> = []
  instance.editor.action((ctx) => {
    const view = ctx.get(editorViewCtx)
    view.state.doc.descendants((node) => {
      if (node.type.name === 'thicket_callout') found.push({ ...node.attrs })
    })
  })
  return found
}

/** Attrs of every ordinary blockquote (must stay untouched for non-callouts). */
function blockquoteCount(instance: ThicketMilkdown): number {
  let count = 0
  instance.editor.action((ctx) => {
    const view = ctx.get(editorViewCtx)
    view.state.doc.descendants((node) => {
      if (node.type.name === 'blockquote') count += 1
    })
  })
  return count
}

const DOC = [
  '> [!NOTE]',
  '> Plain note body.',
  '',
  '> [!TIP] Shortcut',
  '> Tip with inline title.',
  '',
  '> [!MYSTERY]',
  '> Unknown marker renders as NOTE.',
  '',
].join('\n')

describe('thicket_callout node', () => {
  it('parses alert blockquotes into callout nodes with marker, type and title', async () => {
    await withEditor(DOC, (instance) => {
      expect(callouts(instance)).toEqual([
        { marker: 'NOTE', type: 'NOTE', title: '' },
        { marker: 'TIP', type: 'TIP', title: 'Shortcut' },
        // Unknown markers render as NOTE (markdown.md §3.3) but keep the
        // raw marker so serialization stays byte-exact.
        { marker: 'MYSTERY', type: 'NOTE', title: '' },
      ])
    })
  })

  it('keeps multi-paragraph and list bodies inside the callout', async () => {
    const md = [
      '> [!WARNING]',
      '> First paragraph.',
      '>',
      '> Second paragraph.',
      '>',
      '> - list item',
      '',
    ].join('\n')
    await withEditor(md, (instance) => {
      expect(callouts(instance)).toEqual([{ marker: 'WARNING', type: 'WARNING', title: '' }])
      // Body blocks live inside the callout node.
      instance.editor.action((ctx) => {
        const view = ctx.get(editorViewCtx)
        let blocks = 0
        view.state.doc.descendants((node, _pos, parent) => {
          if (parent?.type.name === 'thicket_callout' && node.type.name !== 'thicket_callout')
            blocks += 1
        })
        expect(blocks).toBeGreaterThanOrEqual(3)
      })
    })
  })

  it('parses a marker-only callout', async () => {
    await withEditor('> [!NOTE]\n', (instance) => {
      expect(callouts(instance)).toEqual([{ marker: 'NOTE', type: 'NOTE', title: '' }])
    })
  })

  it('leaves ordinary blockquotes alone', async () => {
    const md = '> Just a quote.\n\n> [not a marker\n\n> Continues\n> here.\n'
    await withEditor(md, (instance) => {
      expect(callouts(instance)).toEqual([])
      expect(blockquoteCount(instance)).toBe(3)
    })
  })

  it('leaves blockquotes with marks in the marker line alone', async () => {
    await withEditor('> [!NOTE] **bold title**\n> body\n', (instance) => {
      expect(callouts(instance)).toEqual([])
    })
  })

  it('serializes edited callouts back to alert syntax that re-parses identically', async () => {
    const md = ['> [!TIP] Shortcut', '> Tip with inline title.', '', 'After text.', ''].join('\n')
    await withEditor(md, (instance) => {
      // Simulate an edit: replace the body text of the callout.
      let edited = false
      instance.editor.action((ctx) => {
        const view = ctx.get(editorViewCtx)
        view.state.doc.descendants((node, pos) => {
          if (edited || node.type.name !== 'thicket_callout') return true
          edited = true
          const body = node.child(0)
          const bodyFrom = pos + 1 // start of the body paragraph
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
      expect(out).toContain('> [!TIP] Shortcut')
      expect(out).toContain('Edited body.')
      expect(out).toContain('After text.')

      // The output must parse back to the same callout attrs.
      return withEditor(out, (reparse) => {
        expect(callouts(reparse)).toEqual([{ marker: 'TIP', type: 'TIP', title: 'Shortcut' }])
      })
    })
  })

  it('serializes an unknown marker verbatim after an edit', async () => {
    const md = '> [!MYSTERY]\n> body\n'
    await withEditor(md, (instance) => {
      instance.editor.action((ctx) => {
        const view = ctx.get(editorViewCtx)
        view.dispatch(view.state.tr.insertText('!', view.state.doc.content.size))
      })
      const out = instance.getMarkdown()
      expect(out).toContain('[!MYSTERY]')
      return withEditor(out, (reparse) => {
        expect(callouts(reparse)).toEqual([{ marker: 'MYSTERY', type: 'NOTE', title: '' }])
      })
    })
  })

  it('edits the title through the node view', async () => {
    await withEditor('> [!NOTE]\n> body\n', (instance) => {
      const input = document.querySelector<HTMLInputElement>('input.thicket-callout-title')
      expect(input?.value).toBe('')
      input!.value = 'New title'
      input!.dispatchEvent(new Event('input', { bubbles: true }))
      expect(callouts(instance)).toEqual([{ marker: 'NOTE', type: 'NOTE', title: 'New title' }])
      expect(instance.getMarkdown()).toContain('> [!NOTE] New title')
    })
  })
})
