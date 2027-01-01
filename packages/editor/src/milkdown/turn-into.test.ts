/**
 * Turn into keeps everything or does nothing (R9-F30 to F35): conversions
 * from empty, nested, table-holding and wiki-link starts.
 */
import { afterEach, describe, expect, it } from 'vitest'
import type { Node as ProseNode } from '@milkdown/kit/prose/model'
import { AllSelection, TextSelection } from '@milkdown/kit/prose/state'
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
        expect(ran).toBe(start === '' || id !== 'codeBlock') // R9-F35: code stays code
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

describe('inline content turned into a code block keeps its source (R9-F31)', () => {
  const ID = '0198a000-0000-7000-8000-000000000001'
  for (const source of [
    'anchor [[Some Page]] tail',
    `see [[Some Page|${ID}]]`,
    'see [[target|alias]]',
    'an ![[embed.png]] here',
    'a <b>tag</b> here',
    'an ![image](img.png "title") here',
    'a [link](https://x.example "title") here',
    'a [link with **bold** inside](https://x.example) here',
    '[![linked image](img.png)](https://x.example)',
    '**bold** *italic* ~~struck~~ `code`',
    '*italic with **bold** inside*',
    '[`code link`](https://x.example)',
  ]) {
    it(source, async () => {
      const { ran, doc } = await turn(`${source}\n`, 'codeBlock')
      expect(ran).toBe(true)
      expect(names(doc)).toEqual(['code_block'])
      expect(doc.textContent).toBe(source)
    })
  }

  it('a footnote reference', async () => {
    const { doc } = await turn('text[^1]\n\n[^1]: note\n', 'codeBlock')
    expect(doc.child(0).textContent).toBe('text[^1]')
    expect(names(doc)).toEqual(['code_block', 'footnote_definition'])
  })

  it('a wiki link next to a line break', async () => {
    const { doc } = await turn('[[Some Page]]\\\nsecond line\n', 'codeBlock')
    expect(doc.textContent).toBe('[[Some Page]]\nsecond line')
  })

  it('plain text stays as it is, without escapes', async () => {
    const { doc } = await turn('1 \\* 2 \\[x]\\\nnext\n', 'codeBlock')
    expect(doc.textContent).toBe('1 * 2 [x]\nnext')
  })
})

describe('a wiki link survives every other kind (R9-F31)', () => {
  for (const id of KINDS.filter((kind) => kind !== 'codeBlock')) {
    it(id, async () => {
      const { ran, markdown } = await turn('anchor [[Some Page]] tail\n', id)
      expect(ran).toBe(true)
      expect(markdown).toContain('anchor [[Some Page]] tail')
    })
  }
})

const TABLE = ['| H1 | H2 |', '| --- | --- |', '| c1 | c2 |']
const CODE = ['```js', 'code line', '```']

/** `lines` wrapped in each container kind, as Markdown. */
const WRAP: Record<string, (lines: string[]) => string> = {
  quote: (lines) => lines.map((line) => `> ${line}`).join('\n') + '\n',
  callout: (lines) => ['> [!TIP] Lead', ...lines.map((line) => `> ${line}`)].join('\n') + '\n',
  toggle: (lines) =>
    ['<details>', '<summary>Lead</summary>', '', ...lines, '', '</details>'].join('\n') + '\n',
}

describe('wrapped content is kept (R9-F32)', () => {
  for (const [container, wrap] of Object.entries(WRAP)) {
    const lead = container === 'quote' ? [] : ['Lead']

    it(`${container} holding a nested list turns into every list kind`, async () => {
      const start = wrap(['intro', '', '- one **bold**', '  - sub [[Some Page]]', '- two'])
      for (const id of LIST_KINDS) {
        const { ran, doc } = await turn(start, id)
        expect(ran, id).toBe(true)
        expect(doc.childCount).toBe(1)
        const items = doc.child(0).children
        expect(items.map((item) => item.child(0).textContent)).toEqual([
          ...lead,
          'intro',
          'one bold',
          'two',
        ])
        const one = items[lead.length + 1]
        expect(one.child(0).toString()).toBe('paragraph("one ", strong("bold"))')
        expect(names(one.child(1).child(0).child(0))).toEqual(['text', 'thicket_wikilink'])
      }
    })

    for (const [held, lines] of Object.entries({
      table: TABLE,
      'code block': CODE,
      quote: ['> inner'],
    })) {
      it(`${container} holding a ${held} does not turn into a list`, async () => {
        for (const id of LIST_KINDS) {
          const { ran, doc, before } = await turn(wrap(['intro', '', ...lines]), id)
          expect(ran, id).toBe(false)
          expect(doc.eq(before)).toBe(true)
        }
      })

      it(`${container} holding a ${held} is unwrapped around it`, async () => {
        for (const id of ['text', 'heading2']) {
          const { ran, doc, before } = await turn(wrap(['intro', '', ...lines]), id)
          expect(ran, id).toBe(true)
          expect(doc.children.slice(0, -1).map((block) => block.textContent)).toEqual([
            ...lead,
            'intro',
          ])
          expect(doc.lastChild!.eq(before.child(0).lastChild!)).toBe(true)
        }
      })
    }

    it(`${container} turned into another wrapper keeps its first line and blocks`, async () => {
      for (const id of CONTAINER_KINDS.filter((kind) => kind !== container)) {
        const { ran, doc, before } = await turn(wrap(['intro', '', ...TABLE]), id)
        expect(ran, id).toBe(true)
        expect(doc.childCount).toBe(1)
        expect(doc.child(0).children.map((block) => block.type.name)).toEqual([
          ...lead.map(() => 'paragraph'),
          'paragraph',
          'table',
        ])
        expect(doc.child(0).textContent).toBe([...lead, before.child(0).textContent].join(''))
      }
    })

    it(`${container} turned into itself stays as it is`, async () => {
      const { ran, doc, before } = await turn(wrap(['intro']), container)
      expect(ran).toBe(false)
      expect(doc.eq(before)).toBe(true)
    })
  }

  for (const [held, lines] of Object.entries({
    table: TABLE,
    'code block': CODE,
    quote: ['> inner **bold**'],
    image: ['![alt](img.png)'],
  })) {
    it(`a list item holding a ${held} keeps it when turned into text`, async () => {
      const start = ['- item', '', ...lines.map((line) => `  ${line}`), '', '- last', ''].join('\n')
      for (const id of ['text', 'heading2']) {
        const { ran, doc, before } = await turn(start, id)
        expect(ran, id).toBe(true)
        expect(doc.childCount).toBe(3)
        expect(doc.child(0).textContent).toBe('item')
        expect(doc.child(1).eq(before.child(0).child(0).child(1))).toBe(true)
        expect(doc.child(2).textContent).toBe('last')
      }
    })
  }

  it('items joined from a wrapped list keep their blocks apart in the Markdown', async () => {
    const { markdown } = await turn('> - first\n>\n>   second\n', 'orderedList')
    expect(markdown).toBe('1. first\n\n   second\n')
  })

  it('a toggle inside a quote does not end up inside another toggle', async () => {
    const start = WRAP.quote(['intro', '', ...WRAP.toggle(['body']).trimEnd().split('\n')])
    const { ran, doc, before } = await turn(start, 'toggle')
    expect(before.toString()).toContain('thicket_toggle')
    expect(ran).toBe(false)
    expect(doc.eq(before)).toBe(true)
  })
})

describe('a divider is kept (R9-F33)', () => {
  it('in a list item turned into text, at any depth', async () => {
    const start = '- item\n\n  ***\n\n  - sub\n\n    ***\n- last\n'
    for (const id of TEXT_KINDS) {
      const { ran, doc } = await turn(start, id)
      expect(ran, id).toBe(true)
      const kind = id === 'text' ? 'paragraph' : 'heading'
      expect(names(doc)).toEqual([kind, 'hr', kind, 'hr', kind])
      expect(doc.children.map((block) => block.textContent)).toEqual([
        'item',
        '',
        'sub',
        '',
        'last',
      ])
    }
  })

  for (const [container, wrap] of Object.entries(WRAP)) {
    it(`in a ${container}: unwrapped as text, declined as a list`, async () => {
      const start = wrap(['intro', '', '***', '', 'outro'])
      const text = await turn(start, 'text')
      expect(names(text.doc).slice(-3)).toEqual(['paragraph', 'hr', 'paragraph'])
      for (const id of LIST_KINDS) {
        const { ran, doc, before } = await turn(start, id)
        expect(ran, id).toBe(false)
        expect(doc.eq(before)).toBe(true)
      }
    })
  }
})

describe('nested lists change with the list around them (R9-F34)', () => {
  const START = [
    '- one **bold**',
    '  1. sub [[Some Page]]',
    '     - [x] deep',
    '  2. next',
    '- two',
    '',
  ]
  const RESULT: Record<string, string> = {
    bulletList: [
      '- one **bold**',
      '  - sub [[Some Page]]',
      '    - deep',
      '  - next',
      '- two',
      '',
    ].join('\n'),
    orderedList: [
      '1. one **bold**',
      '   1. sub [[Some Page]]',
      '      1. deep',
      '   2. next',
      '2. two',
      '',
    ].join('\n'),
    taskList: [
      '- [ ] one **bold**',
      '  - [ ] sub [[Some Page]]',
      '    - [x] deep',
      '  - [ ] next',
      '- [ ] two',
      '',
    ].join('\n'),
  }
  for (const id of LIST_KINDS) {
    it(`a list with mixed sub-lists turns into ${id}`, async () => {
      const { ran, markdown } = await turn(START.join('\n'), id)
      expect(ran).toBe(true)
      expect(markdown).toBe(RESULT[id])
    })

    it(`a wrapped list with mixed sub-lists turns into ${id}`, async () => {
      const { ran, markdown } = await turn(WRAP.quote(START.slice(0, -1)), id)
      expect(ran).toBe(true)
      expect(markdown).toBe(RESULT[id])
    })
  }

  it('a table next to a sub-list is kept', async () => {
    const start = ['- one', '', ...TABLE.map((line) => `  ${line}`), '', '  - sub', ''].join('\n')
    const { doc, before } = await turn(start, 'orderedList')
    const item = doc.child(0).child(0)
    expect(names(item)).toEqual(['paragraph', 'table', 'ordered_list'])
    expect(item.child(1).eq(before.child(0).child(0).child(1))).toBe(true)
  })
})

describe('a code block turned into a code block (R9-F35)', () => {
  it('stays as it is, with its language', async () => {
    const { ran, doc, before } = await turn('```js\nwords\n```\n', 'codeBlock')
    expect(ran).toBe(false)
    expect(doc.eq(before)).toBe(true)
  })

  it('keeps its language in a selection with other blocks', async () => {
    const { instance, view } = await load('plain\n\n```js\nwords\n```\n')
    const { tr, doc } = view.state
    view.dispatch(tr.setSelection(TextSelection.create(doc, 1, doc.content.size - 1)))
    expect(runBlockAction(blockActions(view.state.schema), view, 'codeBlock')).toBe(true)
    expect(instance.getMarkdown()).toBe('```\nplain\n```\n\n```js\nwords\n```\n')
  })
})

/**
 * Every start against every kind (R9-F03): a conversion that declines changes
 * nothing; one that runs loses no text, mark, link, image or block, and its
 * Markdown loads back as the same document.
 */
describe('no conversion loses content (R9-F03)', () => {
  const INLINE = 'a **b** [c](https://x.example) ![i](i.png) [[Some Page]] `d`'
  const NESTED = [`- ${INLINE}`, '  1. sub **deep**', '     - [x] [[Done Page]]', '- last']
  const held: Record<string, string[]> = {
    text: [INLINE],
    heading: [`## ${INLINE}`],
    'empty line': [''],
    'nested list': NESTED,
    table: ['before', '', ...TABLE, '', 'after'],
    'code block': ['before', '', ...CODE],
    divider: ['before', '', '***', '', 'after'],
    quote: ['before', '', `> ${INLINE}`],
    image: ['before', '', '![i](i.png)'],
    'list holding a table': ['- item', '', ...TABLE.map((line) => `  ${line}`), '- last'],
    'list holding two paragraphs': ['- one', '', '  two'],
  }
  const starts: Record<string, string> = {}
  for (const [name, lines] of Object.entries(held)) {
    starts[name] = `${lines.join('\n')}\n`
    for (const [container, wrap] of Object.entries(WRAP)) {
      starts[`${container} holding: ${name}`] = wrap(lines)
    }
  }

  /** What must survive, in document order: each line of text with its marks,
   * inline nodes with their attributes, and blocks that hold no text. */
  function pieces(doc: ProseNode): string[] {
    const out: string[] = []
    doc.descendants((node) => {
      if (node.type.name === 'table') {
        out.push(node.toString())
        return false
      }
      const lead = String(node.attrs.summary ?? (node.attrs.marker && node.attrs.title) ?? '')
      if (lead !== '') out.push(lead)
      if (node.isText) {
        const marks = node.marks.map((mark) => `${mark.type.name}${mark.attrs.href ?? ''}`).sort()
        for (const line of node.text!.split('\n')) out.push([...marks, line].join('|'))
      } else if (node.isLeaf && node.type.name !== 'hardbreak' && !node.isTextblock) {
        out.push(`${node.type.name}${JSON.stringify(node.attrs)}`)
      }
      return true
    })
    return out
  }

  /** The document as it loads back: an empty line between blocks is not
   * stored in Markdown. */
  const shape = (doc: ProseNode) => doc.toString().replaceAll(/, paragraph(?=[,)])/g, '')

  for (const [name, start] of Object.entries(starts)) {
    it(name, async () => {
      for (const id of KINDS) {
        const { instance, view } = await load(start)
        const before = view.state.doc
        view.dispatch(view.state.tr.setSelection(new AllSelection(before)))
        const ran = runBlockAction(blockActions(view.state.schema), view, id)
        const doc = view.state.doc
        if (!ran) {
          expect(doc.eq(before), id).toBe(true)
          continue
        }
        if (id === 'codeBlock') {
          // One code block per block, holding its source.
          const source = start.replace(/^## |^```.*\n?/gm, '').trimEnd()
          expect(doc.children.map((block) => block.textContent).join('\n\n')).toBe(source)
        } else {
          const wrapped = id === 'toggle' ? ['Toggle'] : [] // the new toggle's own summary
          expect(pieces(doc), id).toEqual([...wrapped, ...pieces(before)])
        }
        const reloaded = await load(instance.getMarkdown())
        expect(shape(reloaded.view.state.doc), `${id}, saved and loaded`).toBe(shape(doc))
      }
    })
  }
})

describe('a heading 3 cannot hold a line break (R9-F40)', () => {
  for (const [name, start] of [
    ['paragraph', 'one\\\ntwo\n'],
    ['code block', '```py\ndef f():\n    return 1\n```\n'],
    ['list item', '- one\\\n  two\n'],
    ['quote', '> one\\\n> two\n'],
  ]) {
    it(`a ${name} with line breaks stays as it is`, async () => {
      const { ran, doc, before } = await turn(start, 'heading3')
      expect(ran).toBe(false)
      expect(doc.eq(before)).toBe(true)
    })

    it(`a ${name} with line breaks keeps them as a heading 2`, async () => {
      const { ran, doc, markdown } = await turn(start, 'heading2')
      expect(ran).toBe(true)
      const reloaded = await load(markdown)
      expect(reloaded.view.state.doc.toString()).toBe(doc.toString())
    })
  }

  it('a soft line break is kept in a heading 3', async () => {
    const { ran, markdown } = await turn('one\ntwo\n', 'heading3')
    expect(ran).toBe(true)
    expect((await load(markdown)).view.state.doc.textContent).toBe('one\ntwo')
  })
})

describe('a toggle is not nested at any depth (R9-F41)', () => {
  const inner = ['<details>', '<summary>Sum</summary>', '', 'body', '', '</details>']
  for (const [name, lines] of Object.entries({
    'a list item': ['- item', '', ...inner.map((line) => `  ${line}`)],
    'a quote in a list item': ['- item', '', ...inner.map((line) => `  > ${line}`)],
    'a list in a quote': ['> - item', '>', ...inner.map((line) => `>   ${line}`)],
  })) {
    it(`${name} holding a toggle does not turn into a toggle`, async () => {
      const { ran, doc, before } = await turn(`${lines.join('\n')}\n`, 'toggle')
      expect(before.toString()).toContain('thicket_toggle')
      expect(ran).toBe(false)
      expect(doc.eq(before)).toBe(true)
    })
  }
})

describe('an HTML block is not put into a heading (R9-F42)', () => {
  for (const id of ['heading1', 'heading2', 'heading3']) {
    it(id, async () => {
      const { ran, doc, before } = await turn('<div>\nhi\n</div>\n', id)
      expect(ran).toBe(false)
      expect(doc.eq(before)).toBe(true)
    })
  }

  it('inline HTML still turns into a heading', async () => {
    const { ran, markdown } = await turn('a <b>tag</b> here\n', 'heading1')
    expect(ran).toBe(true)
    expect(markdown).toBe('# a <b>tag</b> here\n')
  })
})

describe('code block source stays valid Markdown (R9-F43)', () => {
  /** The links and inline code of a document, with what they hold. */
  function marked(doc: ProseNode): string[] {
    const out: string[] = []
    doc.descendants((node) => {
      for (const mark of node.marks) {
        out.push(
          `${mark.type.name} ${node.text} ${mark.attrs.href ?? ''} ${mark.attrs.title ?? ''}`,
        )
      }
    })
    return out
  }

  for (const source of [
    'use `` a ` b `` here',
    'and ```` ``` ```` here',
    'edge `` `tick `` here',
    '[spaces](<a b c.md>)',
    '[one paren](<x)y>)',
    '[balanced](https://x.example/a_(b))',
    '[title](u "a \\"quoted\\" title")',
  ]) {
    it(source, async () => {
      const original = await load(`${source}\n`)
      const { doc } = await turn(`${source}\n`, 'codeBlock')
      const back = await load(`${doc.textContent}\n`)
      expect(marked(back.view.state.doc)).toEqual(marked(original.view.state.doc))
    })
  }
})

describe('a numbered list keeps its start number (R9-F45)', () => {
  for (const [name, start, result] of [
    ['as a numbered list', '5. five\n6. six\n', '5. five\n6. six\n'],
    ['nested', '- one\n\n  3. three\n', '1. one\n\n   3. three\n'],
    ['unwrapped from a quote', '> 5. five\n> 6. six\n', '5. five\n6. six\n'],
  ]) {
    it(name, async () => {
      const { ran, markdown } = await turn(start, 'orderedList')
      expect(ran).toBe(true)
      expect(markdown).toBe(result)
      expect((await load(markdown)).view.state.doc.toString()).toContain('ordered_list')
    })
  }
})
