import { describe, it, expect } from 'vitest'
import { calloutType, parseCalloutMarker } from '../milkdown/callout'
import { escapeWikiDisplay, displayTitle } from '../milkdown/wiki-link'

describe('callout stub', () => {
  it('maps known markers and falls back to NOTE', () => {
    expect(calloutType('tip')).toBe('TIP')
    expect(calloutType('MYSTERY')).toBe('NOTE')
  })

  it('parses the marker line with optional title', () => {
    expect(parseCalloutMarker('> [!NOTE]'.replace('> ', ''))).toEqual({ type: 'NOTE', title: '' })
    expect(parseCalloutMarker('[!WARNING] Be careful')).toEqual({
      type: 'WARNING',
      title: 'Be careful',
    })
    expect(parseCalloutMarker('plain quote')).toBeNull()
  })
})

describe('wiki-link stub', () => {
  it('escapes lookalike characters per markdown.md §3.1', () => {
    expect(escapeWikiDisplay('a[b]|c')).toBe('a［b］｜c')
    expect(escapeWikiDisplay('plain')).toBe('plain')
  })

  it('delegates resolution to the injected prop', () => {
    const deps = {
      onLinkSearch: async () => [],
      resolveLink: (id: string) =>
        id === 'known' ? { title: 'Known page', exists: true } : undefined,
      onNavigate: () => {},
    }
    expect(displayTitle(deps, 'known', 'fallback')).toEqual({ title: 'Known page', exists: true })
    expect(displayTitle(deps, 'unknown', 'fallback')).toEqual({ title: 'fallback', exists: false })
  })
})
