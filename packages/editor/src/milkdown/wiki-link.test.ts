/**
 * Wiki-link text helpers (M2-T08a): parsing the three §3.1 forms, formatting
 * them back byte-exact, and the text scanner's edge cases from the corpus.
 */
import { describe, expect, it } from 'vitest'
import { WIKI_LINK_RE, formatWikiLink, parseWikiLinkInner } from '../milkdown/wiki-link'

const UUID = '0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e'

function scanAll(text: string): string[] {
  WIKI_LINK_RE.lastIndex = 0
  return Array.from(text.matchAll(new RegExp(WIKI_LINK_RE.source, 'g'))).map((m) => m[1])
}

describe('parseWikiLinkInner', () => {
  it('parses the plain form', () => {
    expect(parseWikiLinkInner('Page title')).toEqual({
      target: 'Page title',
      title: 'Page title',
      pageId: null,
    })
  })

  it('parses the resolved form with a uuid target', () => {
    expect(parseWikiLinkInner(`Page title|${UUID}`)).toEqual({
      target: 'Page title',
      title: 'Page title',
      pageId: UUID,
    })
  })

  it('treats a non-uuid pipe as an Obsidian alias', () => {
    expect(parseWikiLinkInner('Other page|shown text')).toEqual({
      target: 'Other page',
      title: 'shown text',
      pageId: null,
    })
  })
})

describe('formatWikiLink', () => {
  it('round-trips all three §3.1 forms', () => {
    for (const inner of ['Page title', `Page title|${UUID}`, 'Other page|shown text']) {
      expect(formatWikiLink(parseWikiLinkInner(inner))).toBe(`[[${inner}]]`)
    }
  })

  it('escapes lookalikes in the display text only', () => {
    expect(formatWikiLink({ target: 'a[b]|c', title: 'a[b]|c', pageId: null })).toBe(
      '[[a［b］｜c]]',
    )
    expect(
      formatWikiLink({
        target: 'Real page',
        title: 'we [ird]|name',
        pageId: UUID,
      }),
    ).toBe(`[[we ［ird］｜name|${UUID}]]`)
  })
})

describe('WIKI_LINK_RE', () => {
  it('matches the corpus link lines', () => {
    expect(scanAll('[[Lookalike ［brackets］ and ｜pipes in display]]')).toEqual([
      'Lookalike ［brackets］ and ｜pipes in display',
    ])
    expect(scanAll('[[No uuid here]]')).toEqual(['No uuid here'])
    expect(scanAll(`[[With dash-id|${UUID}]]`)).toEqual([`With dash-id|${UUID}`])
    expect(scanAll('Nested [[a]] [[b]] adjacent.')).toEqual(['a', 'b'])
    expect(scanAll('Text [[with]] surrounding link text.')).toEqual(['with'])
  })

  it('leaves non-links literal', () => {
    expect(scanAll('[[]]')).toEqual([])
    expect(scanAll('[[[nested]]')).toEqual([])
    expect(scanAll('[[across\nlines]]')).toEqual([])
    expect(scanAll('[[stray]bracket]]')).toEqual([])
    expect(scanAll('[plain](link)')).toEqual([])
  })
})
