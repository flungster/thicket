import { describe, expect, it } from 'vitest'
import { pageTags } from './tags'

describe('pageTags', () => {
  it('mirrors the server: trims, dedupes, skips invalid names', () => {
    expect(pageTags({ tags: ['reading', ' Reading ', 'my tag', '#noisy', 'a,b'] })).toEqual([
      'reading',
    ])
    expect(pageTags({ tags: ' travel ' })).toEqual(['travel'])
  })

  it('skips names that fail the server tags.name CHECK (R2-F06)', () => {
    expect(pageTags({ tags: ['#x', 'ok'] })).toEqual(['ok'])
    expect(pageTags({ tags: ['x'.repeat(65)] })).toEqual([])
    expect(pageTags({ tags: ['é'.repeat(64)] })).toEqual(['é'.repeat(64)])
  })

  it('handles absent and malformed properties', () => {
    expect(pageTags(null)).toEqual([])
    expect(pageTags({ tags: { a: 1 } })).toEqual([])
    expect(pageTags({ tags: [42, null] })).toEqual([])
  })
})
