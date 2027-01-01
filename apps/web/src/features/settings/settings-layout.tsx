import type { ReactNode } from 'react'
import { NavLink } from 'react-router'
import { cn } from '../../lib/cn'
import { useMe } from '../auth/api'

const LINKS = [
  { to: '/settings/general', label: 'General' },
  { to: '/settings/users', label: 'Users' },
  { to: '/settings/tags', label: 'Tags' },
  { to: '/settings/retention', label: 'Data retention' },
  { to: '/settings/backups', label: 'Backups' },
  { to: '/settings/system', label: 'System' },
]

/**
 * SettingsLayout wraps the admin settings pages (FE§2: the settings routes
 * are admin-only). Non-admins get a plain message instead of the page; the
 * API enforces the same rule independently.
 */
export function SettingsLayout({ children }: { children: ReactNode }) {
  const { data: me } = useMe()
  if (!me) return null
  if (me.role !== 'ADMIN') {
    return (
      <main className="mx-auto max-w-xl p-6">
        <h1 className="text-xl font-semibold text-text">Settings</h1>
        <p className="mt-2 text-sm text-text-muted">Admins only.</p>
      </main>
    )
  }
  return (
    <main className="mx-auto flex max-w-xl flex-col gap-6 p-6">
      <h1 className="text-xl font-semibold text-text">Settings</h1>
      <nav className="flex gap-4 border-b border-border" data-testid="settings-nav">
        {LINKS.map((link) => (
          <NavLink
            key={link.to}
            to={link.to}
            className={({ isActive }) =>
              cn(
                'border-b-2 px-1 pb-2 text-sm',
                isActive
                  ? 'border-accent text-text'
                  : 'border-transparent text-text-muted hover:text-text',
              )
            }
          >
            {link.label}
          </NavLink>
        ))}
      </nav>
      {children}
    </main>
  )
}
