import { describe, expect, it } from 'vitest'
import { navItems } from './sidebar'

describe('sidebar navItems (FE§8.5)', () => {
  it('shows Settings to admins', () => {
    expect(navItems(true).map((item) => item.label)).toEqual(['Search', 'Trash', 'Settings'])
  })

  it('hides Settings from everyone else', () => {
    expect(navItems(false).map((item) => item.label)).toEqual(['Search', 'Trash'])
  })
})
