import { describe, expect, it } from 'vitest'
import { navItems } from './sidebar'

describe('sidebar navItems (FE§3.1, FE§8.5)', () => {
  it('pins Trash and Settings at the bottom for admins', () => {
    expect(navItems(true).map((item) => item.label)).toEqual(['Trash', 'Settings'])
  })

  it('hides Settings from everyone else', () => {
    expect(navItems(false).map((item) => item.label)).toEqual(['Trash'])
  })
})
