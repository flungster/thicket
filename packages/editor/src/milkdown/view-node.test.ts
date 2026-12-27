/**
 * thicket_view node tests (M5-T08a, specs/markdown.md §3.5): the fence parses
 * into a `thicket_view` node carrying the collection and view keys, and an
 * edited node serializes back to the same fence shape. The slash item inserts
 * the node through the app's picker.
 */
import { describe, it, expect } from 'vitest'
import { TextSelection } from '@milkdown/kit/prose/state'
import { createMilkdown, type ThicketMilkdown } from './create'
import { filterSlashItems, slashItems } from './slash'
import { editorViewCtx } from '../pm'

const FENCE = [
  '```thicket-view',
  'collection: 0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e',
  'view: 0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b',
  '```',
].join('\n')

async function withEditor<T>(
  markdown: string,
  fn: (instance: ThicketMilkdown) => T,
  options: Parameters<typeof createMilkdown>[2] = {},
): Promise<T> {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown, options)
  try {
    await new Promise((resolve) => setTimeout(resolve, 0))
    return fn(instance)
  } finally {
    await instance.destroy()
    root.remove()
  }
}

/** Attrs of every thicket_view in the document, in order. */
function views(instance: ThicketMilkdown): Array<Record<string, unknown>> {
  const found: Array<Record<string, unknown>> = []
  instance.editor.action((ctx) => {
    const view = ctx.get(editorViewCtx)
    view.state.doc.descendants((node) => {
      if (node.type.name === 'thicket_view') found.push({ ...node.attrs })
    })
  })
  return found
}

describe('thicket_view node', () => {
  it('parses the fence into a node with the two keys', async () => {
    await withEditor(`Intro.\n\n${FENCE}\n\nOutro.`, (instance) => {
      expect(views(instance)).toEqual([
        {
          collection: '0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e',
          view: '0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b',
          // A parsed fence keeps its body bytes (R6-F45).
          raw: 'collection: 0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e\nview: 0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b',
        },
      ])
    })
  })

  it('keeps the fence bytes when they are not in the corpus shape', async () => {
    // Reversed key order, an unknown line and a missing view: all stay.
    const odd = [
      '```thicket-view',
      'view: 0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b',
      'limit: 5',
      'collection: 0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e',
      '```',
    ].join('\n')
    const bare = [
      '```thicket-view',
      'collection: 0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e',
      '```',
    ].join('\n')
    await withEditor(`${odd}\n\n${bare}`, (instance) => {
      expect(views(instance)).toEqual([
        {
          collection: '0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e',
          view: '0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b',
          raw: 'view: 0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b\nlimit: 5\ncollection: 0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e',
        },
        {
          collection: '0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e',
          view: '',
          raw: 'collection: 0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e',
        },
      ])
      expect(instance.getMarkdown()).toBe(`${odd}\n\n${bare}`) // byte-identical.
    })
  })

  it('round-trips the corpus fence byte-identically after an edit', async () => {
    // A byte-exact edit elsewhere must not disturb the fence, and once the
    // node is re-serialized it keeps the same shape.
    await withEditor(`Intro.\n\n${FENCE}\n\nOutro.\n`, (instance) => {
      instance.editor.action((ctx) => {
        const view = ctx.get(editorViewCtx)
        const pos = view.state.doc.content.size - 1
        view.dispatch(view.state.tr.insertText('!', pos))
      })
      expect(instance.getMarkdown()).toBe(`Intro.\n\n${FENCE}\n\nOutro.!\n`)
    })
  })

  it('ignores other fence languages', async () => {
    await withEditor('```js\nconst a = 1\n```', (instance) => {
      expect(views(instance)).toEqual([])
      expect(instance.getMarkdown()).toBe('```js\nconst a = 1\n```')
    })
  })

  it('hands the node container to the app through onEmbedMount', async () => {
    const mounted: Array<{ container: HTMLElement; collection: string; view: string }> = []
    await withEditor(
      FENCE,
      () => {
        expect(mounted).toHaveLength(1)
        const { container, collection, view } = mounted[0]!
        expect(collection).toBe('0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e')
        expect(view).toBe('0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b')
        expect(document.body.contains(container)).toBe(true)
        expect(container.textContent).toBe('')
      },
      {
        onEmbedMount: (container, collectionId, viewId) =>
          mounted.push({ container, collection: collectionId, view: viewId }),
      },
    )
  })

  it('shows the fence without an app renderer', async () => {
    await withEditor(FENCE, () => {
      const root = document.body.querySelector('.thicket-view-body')
      expect(root?.textContent).toContain('```thicket-view')
    })
  })

  it('keeps key and paste events inside the embed container', async () => {
    // The app renders an input into the container; its events must stay in
    // the embed and never reach the document (R6-F22).
    let input: HTMLInputElement | undefined
    await withEditor(
      FENCE,
      (instance) => {
        const before = instance.getMarkdown()

        // Put the cursor right after the embed, where Backspace and Delete
        // would otherwise eat it.
        instance.editor.action((ctx) => {
          const view = ctx.get(editorViewCtx)
          let posAfter: number | undefined
          view.state.doc.descendants((node, offset) => {
            if (node.type.name === 'thicket_view') posAfter = offset + node.nodeSize
            return true
          })
          expect(posAfter).toBeTruthy()
          view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, posAfter!)))
        })

        const fireKey = (key: string) => {
          input!.focus()
          input!.dispatchEvent(
            new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }),
          )
        }

        fireKey('Enter') // Enter does not split the node...
        expect(instance.getMarkdown()).toBe(before)
        fireKey('Backspace') // Backspace does not delete it...
        expect(instance.getMarkdown()).toBe(before)
        fireKey('Delete') // neither does Delete...
        expect(instance.getMarkdown()).toBe(before)

        // A paste carrying text that must stay out of the document. jsdom has no DataTransfer,
        // so a plain object plays clipboardData; without it the test passes with no paste at all.
        const data = { getData: (type: string) => (type === 'text/plain' ? 'injected' : '') }
        const paste = new Event('paste', { bubbles: true, cancelable: true }) // and a paste...
        Object.defineProperty(paste, 'clipboardData', { value: data }) // ... with text on the event.
        input!.dispatchEvent(paste)
        expect(instance.getMarkdown()).toBe(before) // ... still the same fence.
      },
      {
        onEmbedMount: (container) => {
          input = document.createElement('input')
          container.appendChild(input) // the embed owns this input...
        },
      },
    )
  })
})

describe('Collection view slash item', () => {
  it('is gated on the app picker', async () => {
    await withEditor('', (instance) => {
      instance.editor.action((ctx) => {
        const view = ctx.get(editorViewCtx)
        const items = slashItems(view.state.schema)
        expect(items.map((i) => i.id)).not.toContain('collectionView')
        const withPicker = slashItems(view.state.schema, {
          onPickCollectionView: async () => null,
        })
        expect(filterSlashItems(withPicker, 'collection').map((i) => i.id)).toContain(
          'collectionView',
        )
      })
    })
  })

  it('inserts the node the picker resolves to', async () => {
    const root = document.createElement('div')
    document.body.appendChild(root)
    const instance = await createMilkdown(root, '', {
      onPickCollectionView: async () => ({
        collectionId: '0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e',
        viewId: '0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b',
      }),
    })
    try {
      instance.editor.action((ctx) => {
        const view = ctx.get(editorViewCtx)
        const items = slashItems(view.state.schema, {
          onPickCollectionView: async () => ({
            collectionId: '0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e',
            viewId: '0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b',
          }),
        })
        const item = items.find((i) => i.id === 'collectionView')
        expect(item).toBeTruthy()
        expect(item!.run(view)).toBe(true)
      })
      // The picker resolves after run(); the node lands in the document.
      await new Promise((resolve) => setTimeout(resolve, 0))
      expect(views(instance)).toEqual([
        {
          collection: '0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e',
          view: '0198a1b2-3c4d-7e5f-6a7b-8c9d0e1f2a3b',
          raw: null, // slash-inserted nodes have no parsed body.
        },
      ])
      expect(instance.getMarkdown()).toContain('```thicket-view')
    } finally {
      await instance.destroy()
      root.remove()
    }
  })
})
