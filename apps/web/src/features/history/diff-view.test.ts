import { describe, expect, it } from 'vitest'
import { diffRows } from './diff-view'

describe('diffRows', () => {
  it('marks identical text as unchanged rows', () => {
    const rows = diffRows('a\nb\n', 'a\nb\n')
    expect(rows.every((row) => row.kind === 'same')).toBe(true)
    expect(rows).toHaveLength(2)
  })

  it('marks pure insertions and deletions', () => {
    const added = diffRows('a\n', 'a\nb\n')
    expect(added.map((row) => row.kind)).toEqual(['same', 'added'])
    expect(added[1]?.newText).toBe('b')

    const removed = diffRows('a\nb\n', 'a\n')
    expect(removed.map((row) => row.kind)).toEqual(['same', 'removed'])
    expect(removed[1]?.oldText).toBe('b')
  })

  it('pairs replaced lines into changed rows with word segments', () => {
    const rows = diffRows('the cat sits\n', 'the dog sits\n')
    expect(rows).toHaveLength(1)
    expect(rows[0]?.kind).toBe('changed')
    expect(rows[0]?.oldText).toBe('the cat sits')
    expect(rows[0]?.newText).toBe('the dog sits')
    const segments = rows[0]?.segments ?? []
    expect(segments.some((segment) => segment.text === 'cat' && segment.removed)).toBe(true)
    expect(segments.some((segment) => segment.text === 'dog' && segment.added)).toBe(true)
    // Unchanged words stay plain.
    expect(
      segments.some((segment) => segment.text === 'the ' && !segment.added && !segment.removed),
    ).toBe(true)
  })

  it('pairs only up to the shorter side', () => {
    const rows = diffRows('a\nb\n', 'a\nb\nc\nd\n')
    expect(rows.map((row) => row.kind)).toEqual(['same', 'same', 'added', 'added'])
  })
})
