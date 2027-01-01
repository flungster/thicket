/**
 * Turn into keeps everything or does nothing (R9-F30 to F35): conversions
 * from empty, nested, table-holding and wiki-link starts.
 */
import { afterEach, describe, expect, it } from 'vitest'
import type { Node as ProseNode } from '@milkdown/kit/prose/model'
import { createMilkdown, type ThicketMilkdown } from './create'
import { editorViewCtx } from '../pm'
import { blockActions, runBlockAction } from './actions'

const LIST_KINDS = ['bulletList', 'orderedList', 'taskList']
const CONTAINER_KINDS = ['quote', 'callout', 'toggle']
const TEXT_KINDS = ['text', 'heading1', 'heading2', 'heading3']
const KINDS = [...TEXT_KINDS, ...LIST_KINDS, ...CONTAINER_KINDS, 'codeBlock']

const open: ThicketMilkdown[] = []
afterEach(async () => {
  for (const instance of open.splice(0)) await instance.destroy()
})

async function load(markdown: string) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown)
  open.push(instance)
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view }
}

/** Runs one Turn into from the start of `markdown`. */
async function turn(markdown: string, id: string) {
  const { instance, view } = await load(markdown)
  const before = view.state.doc
  const ran = runBlockAction(blockActions(view.state.schema), view, id)
  return { ran, before, doc: view.state.doc, markdown: instance.getMarkdown() }
}

const names = (node: ProseNode): string[] => node.content.content.map((child) => child.type.name)

describe('from an empty start (R9-F30)', () => {
  const RESULT: Record<string, string> = {
    text: 'paragraph',
    heading1: 'heading',
    heading2: 'heading',
    heading3: 'heading',
    bulletList: 'bullet_list',
    orderedList: 'ordered_list',
    taskList: 'bullet_list',
    quote: 'blockquote',
    callout: 'thicket_callout',
    toggle: 'thicket_toggle',
    codeBlock: 'code_block',
  }
  for (const [label, start] of [
    ['line', ''],
    ['code block', '```js\n```\n'],
  ]) {
    for (const id of KINDS) {
      it(`an empty ${label} turns into ${id}`, async () => {
        const { ran, doc } = await turn(start, id)
        expect(ran).toBe(true)
        expect(names(doc)).toEqual([RESULT[id]])
        expect(doc.textContent).toBe('')
        if (id.startsWith('heading')) expect(doc.child(0).attrs.level).toBe(Number(id.slice(-1)))
      })
    }
  }

  it('a code block keeps the heading level it is turned into', async () => {
    const { doc } = await turn('```js\nwords\n```\n', 'heading3')
    expect(doc.child(0).attrs.level).toBe(3)
  })
})
