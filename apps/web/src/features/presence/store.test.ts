import { afterEach, describe, expect, it, vi } from 'vitest'
import { isPresenceEditing, notePresenceEdit } from './store'

afterEach(() => {
  vi.useRealTimers()
})

describe('presence editing flag', () => {
  it('outlasts one heartbeat interval, then expires', () => {
    vi.useFakeTimers()
    notePresenceEdit('one')
    vi.advanceTimersByTime(20_000)
    expect(isPresenceEditing('one')).toBe(true)
    vi.advanceTimersByTime(5_000)
    expect(isPresenceEditing('one')).toBe(false)
  })

  it('does not carry over to another page', () => {
    notePresenceEdit('one')
    expect(isPresenceEditing('two')).toBe(false)
  })
})
