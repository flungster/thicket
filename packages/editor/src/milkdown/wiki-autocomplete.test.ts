/**
 * Wiki autocomplete tests (M2-T08b): trigger detection, the popup lifecycle
 * (async results, arrow keys, Enter, Escape) and link insertion including
 * the create-page option.
 */
import { describe, expect, it, vi } from 'vitest'
import { createMilkdown } from '../milkdown/create'
import { editorViewCtx } from '../pm'
import type { EditorView } from '@milkdown/kit/prose/view'
import { TextSelection } from '@milkdown/kit/prose/state'
import type { LinkTarget } from '../types'
import {
  buildWikiItems,
  detectWikiTrigger,
  wikiAutoKey,
  type WikiAutoOptions,
} from '../milkdown/wiki-autocomplete'

const UUID = '0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e'
const TARGET: LinkTarget = { id: UUID, title: 'Quokka notes', spaceName: 'Notes' }

async function until(cond: () => boolean, what: string) {
  const start = Date.now()
  while (!cond()) {
    if (Date.now() - start > 2000) throw new Error(`timeout waiting for ${what}`)
    await new Promise((resolve) => setTimeout(resolve, 10))
  }
}

async function makeEditor(markdown: string, options: Partial<WikiAutoOptions> = {}) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown, {
    onLinkSearch: options.onLinkSearch ?? (async () => [TARGET]),
    onCreatePage: options.onCreatePage,
  })
  await new Promise((resolve) => setTimeout(resolve, 0))
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view, root }
}

function press(view: EditorView, key: string): boolean {
  return (
    view.someProp('handleKeyDown', (f) =>
      f(view, new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true })),
    ) ?? false
  )
}

function popup(root: HTMLElement): HTMLElement {
  return root.querySelector('[data-testid="wiki-autocomplete"]') as HTMLElement
}

/** Types text at `pos` and puts the caret behind it, like a real user. */
function typeAt(view: EditorView, text: string, pos: number) {
  const tr = view.state.tr.insertText(text, pos)
  tr.setSelection(TextSelection.create(tr.doc, pos + text.length))
  view.dispatch(tr)
}

function items(root: HTMLElement): string[] {
  return Array.from(root.querySelectorAll('.thicket-wiki-item')).map(
    (el) => el.childNodes[0]?.textContent ?? '',
  )
}

describe('detectWikiTrigger', () => {
  it('detects an open trigger and ignores closed or absent ones', async () => {
    const { view } = await makeEditor('hello [[quok\n')
    const end = view.state.doc.content.size - 1
    view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, end)))
    const detected = detectWikiTrigger(view.state)
    expect(detected?.query).toBe('quok')
    expect(detected && view.state.doc.textBetween(detected.from, detected.to)).toBe('[[quok')
  })

  it('does not fire on completed links', async () => {
    const { view } = await makeEditor('a [[done]] b\n')
    const size = view.state.doc.content.size
    view.dispatch(view.state.tr.setSelection(TextSelection.create(view.state.doc, size)))
    expect(detectWikiTrigger(view.state)).toBeNull()
  })
})

describe('popup lifecycle', () => {
  it('opens on [[, shows async results, Enter inserts the link', async () => {
    const onLinkSearch = vi.fn(async () => [TARGET])
    const { instance, view, root } = await makeEditor('hello\n', { onLinkSearch })
    typeAt(view, ' [[quok', 6)
    await until(() => items(root).includes('Quokka notes'), 'results')
    expect(popup(root).style.display).toBe('block')

    expect(press(view, 'Enter')).toBe(true)
    await until(() => wikiAutoKey.getState(view.state)?.open === false, 'close')
    expect(instance.getMarkdown()).toBe(`hello [[Quokka notes|${UUID}]]\n`)
    expect(onLinkSearch).toHaveBeenCalledWith('quok')
  })

  it('closes on Escape and keeps the typed text (R2-F19)', async () => {
    const { instance, view, root } = await makeEditor('x\n')
    typeAt(view, ' [[ab', 2)
    await until(() => items(root).length > 0, 'results')
    expect(press(view, 'Escape')).toBe(true)
    expect(popup(root).style.display).toBe('none')
    // Escape closes the popup but the user keeps what they typed; only
    // the [[ trigger goes, so nothing serializes with escaped brackets.
    expect(instance.getMarkdown()).toBe('x ab\n')
  })

  it('offers Create page only without an exact match', async () => {
    const onCreatePage = vi.fn(async () => TARGET)
    const { instance, view, root } = await makeEditor('x\n', { onCreatePage })
    typeAt(view, ' [[quok', 2)
    await until(() => items(root).includes('Quokka notes'), 'results')
    expect(items(root)).toEqual(['Quokka notes', 'Create page “quok”'])

    // Arrow down moves to the create row; Enter creates and inserts.
    press(view, 'ArrowDown')
    expect(press(view, 'Enter')).toBe(true)
    await until(() => onCreatePage.mock.calls.length > 0, 'create call')
    expect(onCreatePage).toHaveBeenCalledWith('quok')
    await until(() => instance.getMarkdown().includes(`[[Quokka notes|${UUID}]]`), 'inserted link')
    expect(instance.getMarkdown()).toBe(`x [[Quokka notes|${UUID}]]\n`)
  })

  it('hides the create row when a result matches the query', async () => {
    const { view, root } = await makeEditor('x\n', {
      onCreatePage: async () => TARGET,
      onLinkSearch: async () => [TARGET],
    })
    typeAt(view, ' [[quokka notes', 2)
    await until(() => items(root).includes('Quokka notes'), 'results')
    expect(items(root)).toEqual(['Quokka notes'])
  })
})

describe('buildWikiItems', () => {
  it('maps results and appends the create row', () => {
    const state = {
      open: true,
      query: 'qua',
      from: 0,
      to: 0,
      selected: 0,
      results: [TARGET],
      requestId: 1,
    }
    expect(buildWikiItems(state, false)).toEqual([{ kind: 'link', target: TARGET }])
    expect(buildWikiItems(state, true)).toEqual([
      { kind: 'link', target: TARGET },
      { kind: 'create', title: 'qua' },
    ])
  })
})

describe('typing while a page is being created', () => {
  it.each([
    [
      'after the trigger',
      (view: EditorView) => typeAt(view, ' and more', view.state.selection.from),
    ],
    ['before it', (view: EditorView) => view.dispatch(view.state.tr.insertText('new ', 1))],
  ])('keeps text typed %s', async (_where, type) => {
    let finish = () => {}
    const onCreatePage = vi.fn(
      () => new Promise<LinkTarget>((resolve) => (finish = () => resolve(TARGET))),
    )
    const { instance, view } = await makeEditor('x\n', {
      onLinkSearch: async () => [],
      onCreatePage,
    })
    typeAt(view, ' [[quok', 2)
    await until(() => press(view, 'Enter') && onCreatePage.mock.calls.length > 0, 'create')
    type(view)
    finish()
    await new Promise((resolve) => setTimeout(resolve, 0))

    const markdown = instance.getMarkdown()
    expect(markdown).toContain(`[[Quokka notes|${UUID}]]`)
    expect(markdown).not.toContain('quok]')
    expect(markdown.replace(`[[Quokka notes|${UUID}]]`, 'LINK').trim()).toBe(
      _where === 'before it' ? 'new x LINK' : 'x LINK and more',
    )
    await instance.destroy()
  })
})
