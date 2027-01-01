import { describe, expect, it } from 'vitest'
import { readFilters, updatedAfterFor } from './filters'

describe('readFilters (V1.2-T12)', () => {
  it('reads spaceId, tag and updated from the address', () => {
    const params = new URLSearchParams('q=cat&spaceId=s1&tag=guides&updated=week')
    expect(readFilters(params)).toEqual({ spaceId: 's1', tag: 'guides', updated: 'week' })
  })

  it('defaults to no filters', () => {
    expect(readFilters(new URLSearchParams('q=cat'))).toEqual({ updated: '' })
  })

  it('ignores an unknown updated value', () => {
    const params = new URLSearchParams('q=cat&updated=decade&spaceId=')
    expect(readFilters(params)).toEqual({ updated: '' })
  })
})

describe('updatedAfterFor', () => {
  const now = new Date('2026-06-15T12:30:00.000Z')

  it('maps "any time" to no timestamp', () => {
    expect(updatedAfterFor('', now)).toBeUndefined()
  })

  it('maps today to the local start of the day', () => {
    const after = updatedAfterFor('today', now)
    expect(after).toBeTruthy()
    const parsed = new Date(after as string)
    expect(parsed.getHours()).toBe(0)
    expect(parsed.getMinutes()).toBe(0)
    expect(parsed.getTime()).toBeLessThanOrEqual(now.getTime())
  })

  it('maps the past week to seven days back and the past month to thirty', () => {
    const day = 24 * 60 * 60 * 1000
    expect(new Date(updatedAfterFor('week', now) as string).getTime()).toBe(now.getTime() - 7 * day)
    expect(new Date(updatedAfterFor('month', now) as string).getTime()).toBe(
      now.getTime() - 30 * day,
    )
  })
})
