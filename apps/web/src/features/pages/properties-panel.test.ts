import { describe, expect, it } from 'vitest'
import { formatValue, inferValue } from './properties-panel'

describe('inferValue (YAML-ish, M3-T03b)', () => {
  it('maps true/false to booleans', () => {
    expect(inferValue('draft', 'true')).toBe(true)
    expect(inferValue('draft', 'false')).toBe(false)
  })

  it('leaves near-boolean text as a string', () => {
    expect(inferValue('draft', 'True')).toBe('True')
    expect(inferValue('draft', 'trueish')).toBe('trueish')
  })

  it('maps numeric text to numbers', () => {
    expect(inferValue('priority', '3')).toBe(3)
    expect(inferValue('score', '-1.5')).toBe(-1.5)
    expect(inferValue('note', 'abc')).toBe('abc')
    expect(inferValue('note', '')).toBe('')
  })

  it('splits comma lists only for tags', () => {
    expect(inferValue('tags', 'guides, quokkas ,net')).toEqual(['guides', 'quokkas', 'net'])
    expect(inferValue('tags', '')).toEqual([])
    // A comma list for another key stays text.
    expect(inferValue('aliases', 'a, b')).toBe('a, b')
  })
})

describe('formatValue', () => {
  it('round-trips the inferred forms', () => {
    expect(formatValue(true)).toBe('true')
    expect(formatValue(3)).toBe('3')
    expect(formatValue(['a', 'b'])).toBe('a, b')
    expect(formatValue('text')).toBe('text')
    expect(formatValue(null)).toBe('')
    expect(formatValue(undefined)).toBe('')
  })
})
