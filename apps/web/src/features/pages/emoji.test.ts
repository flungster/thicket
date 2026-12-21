import { describe, expect, it } from 'vitest'
import { EMOJI, filterEmoji } from './emoji'

describe('filterEmoji', () => {
  it('returns the whole set for an empty query', () => {
    expect(filterEmoji('')).toHaveLength(EMOJI.length)
    expect(filterEmoji('   ')).toHaveLength(EMOJI.length)
  })

  it('matches a keyword case-insensitively', () => {
    const results = filterEmoji('Smile')
    expect(results.length).toBeGreaterThan(0)
    expect(results.every((entry) => entry.name.includes('smile'))).toBe(true)
  })

  it('requires every word to match', () => {
    const results = filterEmoji('happy smile')
    expect(results.length).toBeGreaterThan(0)
    expect(
      results.every((entry) => entry.name.includes('happy') && entry.name.includes('smile')),
    ).toBe(true)
  })

  it('finds entries by a secondary keyword', () => {
    // "lol" only appears on the laughing entries.
    const results = filterEmoji('lol')
    expect(results.map((entry) => entry.char)).toContain('😂')
    expect(results.map((entry) => entry.char)).toContain('🤣')
  })

  it('returns nothing for an unmatched query', () => {
    expect(filterEmoji('zzz-not-an-emoji')).toHaveLength(0)
  })
})
