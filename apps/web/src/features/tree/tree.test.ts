import { describe, expect, it, beforeEach } from 'vitest'
import { loadExpanded, saveExpanded } from './tree'

describe('tree expansion state', () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  it('round-trips the expanded set', () => {
    saveExpanded(new Set(['a', 'b']))
    expect(loadExpanded()).toEqual(new Set(['a', 'b']))
  })

  it('is empty without stored state', () => {
    expect(loadExpanded()).toEqual(new Set())
  })

  it('survives corrupt storage', () => {
    window.localStorage.setItem('thicket.tree.expanded', 'not json')
    expect(loadExpanded()).toEqual(new Set())
  })
})
