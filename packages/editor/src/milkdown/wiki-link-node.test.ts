/**
 * Wiki-link node integration (M2-T08a): the three §3.1 syntaxes survive the
 * editor round-trip (untouched blocks via preserveSource, edited blocks via
 * the serializer), and rendered links resolve/style/navigate per the props.
 */
import { describe, expect, it, vi } from 'vitest'
import { createMilkdown } from '../milkdown/create'
import { editorViewCtx } from '../pm'

const UUID = '0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e'

const DOC = [
  '[[Page title]]',
  '',
  `Resolved [[Page title|${UUID}]] and Obsidian [[Other page|shown text]].`,
  '',
  'Text [[with]] surrounding link text.',
  '',
].join('\n')

async function makeEditor(markdown: string, options: Parameters<typeof createMilkdown>[2] = {}) {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown, options)
  await new Promise((resolve) => setTimeout(resolve, 0))
  const view = instance.editor.action((ctx) => ctx.get(editorViewCtx))
  return { instance, view, root }
}

describe('wiki-link round-trip', () => {
  it('serializes an untouched document byte-exact', async () => {
    const { instance } = await makeEditor(DOC)
    expect(instance.getMarkdown()).toBe(DOC)
    await instance.destroy()
  })

  it('rewrites an edited block with the exact [[...]] syntax', async () => {
    const { instance, view } = await makeEditor(`Link [[with]] here.\n`)
    // Edit inside the paragraph that holds the link: the block can no longer
    // keep its source text, so the serializer must regenerate the link.
    view.dispatch(view.state.tr.insertText('EDITED ', 1))
    expect(instance.getMarkdown()).toBe(`EDITED Link [[with]] here.\n`)
    await instance.destroy()
  })

  it('keeps lookalike characters in display text', async () => {
    const doc = '[[Lookalike ［brackets］ and ｜pipes in display]]\n'
    const { instance, view } = await makeEditor(doc)
    view.dispatch(view.state.tr.insertText('x ', 1))
    expect(instance.getMarkdown()).toBe(`x ${doc}`)
    await instance.destroy()
  })
})

describe('wiki-link rendering', () => {
  it('renders resolved links as anchors and unknown ones as missing', async () => {
    const onNavigate = vi.fn()
    const { root } = await makeEditor(`See [[Old title|${UUID}]] and [[Missing page]].\n`, {
      resolveLink: (id) => (id === UUID ? { title: 'Renamed title', exists: true } : undefined),
      onNavigate,
    })
    const link = root.querySelector('a.wikilink')
    expect(link?.textContent).toBe('Renamed title')
    const missing = root.querySelector('.wikilink-missing')
    expect(missing?.tagName).toBe('SPAN')
    expect(missing?.textContent).toBe('Missing page')

    // jsdom's HTMLElement.click() misbehaves here; dispatch directly.
    ;(link as HTMLElement).dispatchEvent(
      new MouseEvent('click', { bubbles: true, cancelable: true }),
    )
    expect(onNavigate).toHaveBeenCalledWith(UUID)
  })

  // The stored text stays unresolved after the server
  // resolves the link, so a uuid-less link looks its title up in the
  // page's links and renders clickable when it has a readable target.
  const TARGET = '0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d9f'
  it('renders unresolved-form links resolved by title', async () => {
    const onNavigate = vi.fn()
    const { root } = await makeEditor('See [[existing page]].\n', {
      resolveByTitle: (title) =>
        title.toLowerCase() === 'existing page'
          ? { pageId: TARGET, title: 'Existing page' }
          : undefined,
      onNavigate,
    })
    const link = root.querySelector('a.wikilink')
    expect(link?.textContent).toBe('Existing page')
    expect((link as HTMLElement).dataset.wikilink).toBe(TARGET)

    ;(link as HTMLElement).dispatchEvent(
      new MouseEvent('click', { bubbles: true, cancelable: true }),
    )
    expect(onNavigate).toHaveBeenCalledWith(TARGET)
  })

  it('keeps a title lookup miss or a null pageId missing', async () => {
    const { root } = await makeEditor('[[existing page]] and [[gone]].\n', {
      resolveByTitle: (title) =>
        title === 'existing page' ? { pageId: '', title: '' } : undefined,
    })
    const links = root.querySelectorAll('.wikilink')
    expect(links).toHaveLength(2)
    for (const link of links) {
      expect(link.tagName).toBe('SPAN')
      expect(link.className).toContain('wikilink-missing')
    }
  })
})

describe('page embeds', () => {
  it.each([
    `![[Other page|${UUID}]]`,
    '![[Other page]]',
    `See ![[Other page|${UUID}]] here.`,
    `Wow!![[Other page]]`,
  ])('keeps %s when its block is edited', async (line) => {
    const { instance, view } = await makeEditor(`${line}\n`)
    view.dispatch(view.state.tr.insertText('x ', 1))
    expect(instance.getMarkdown()).toBe(`x ${line}\n`)
    await instance.destroy()
  })

  it('does not turn an escaped "!" before a link into an embed', async () => {
    const { instance, view } = await makeEditor('Wow\\![[Other page]]\n')
    view.dispatch(view.state.tr.insertText('x ', 1))
    expect(instance.getMarkdown()).toBe('x Wow\\![[Other page]]\n')
    await instance.destroy()
  })
})
