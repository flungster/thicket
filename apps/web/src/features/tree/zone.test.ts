import { describe, expect, it } from 'vitest'
import { zoneAt } from './dnd'

const row = { top: 100, height: 30 }

describe('zoneAt', () => {
  it('maps the top third to before', () => {
    expect(zoneAt(105, row)).toBe('before')
    expect(zoneAt(109, row)).toBe('before')
  })

  it('maps the middle third to inside', () => {
    expect(zoneAt(115, row)).toBe('inside')
    expect(zoneAt(120, row)).toBe('inside')
  })

  it('maps the bottom third to after', () => {
    expect(zoneAt(125, row)).toBe('after')
    expect(zoneAt(129, row)).toBe('after')
  })
})
