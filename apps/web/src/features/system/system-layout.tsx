import { useState, type ReactNode } from 'react'
import { NavLink } from 'react-router'
import { Button } from '../../components/ui/button'
import { cn } from '../../lib/cn'
import { useMe } from '../auth/api'
import { compareVersions, dismissUpdate, dismissedUpdate, useSystemUpdate } from './api'

const LINKS = [
  { to: '/system/status', label: 'Status' },
  { to: '/system/tasks', label: 'Tasks' },
  { to: '/system/logs', label: 'Logs' },
]

/**
 * UpdateNotice shows a dismissible "Update available" notice while a newer
 * release than the running version is cached (FE§2). The dismissal is
 * remembered in the browser per release: dismissing 1.0 hides only 1.0, so
 * a later release (or an upgrade back to the old one) shows again.
 */
function UpdateNotice() {
  const { data } = useSystemUpdate()
  const [dismissed, setDismissed] = useState(false)
  if (!data?.latest) return null
  const latest = data.latest
  if (compareVersions(data.current, latest) >= 0) return null
  if (dismissed || dismissedUpdate() === latest) return null
  return (
    <div
      data-testid="update-notice"
      className="flex items-center justify-between gap-3 rounded border border-border bg-bg-subtle px-3 py-2 text-sm text-text"
    >
      <span>
        Update available: {latest.replace(/^v/, '')} (you are on {data.current.replace(/^v/, '')})
      </span>
      <span className="flex items-center gap-2">
        {data.releaseUrl ? (
          <a
            href={data.releaseUrl}
            target="_blank"
            rel="noreferrer"
            className="text-sm text-accent underline"
          >
            Release notes
          </a>
        ) : null}
        <Button
          variant="ghost"
          onClick={() => {
            dismissUpdate(latest)
            setDismissed(true)
          }}
        >
          Dismiss
        </Button>
      </span>
    </div>
  )
}

/**
 * SystemLayout wraps the admin system pages (FE§2: /system/* is admin-only
 * and read only). Non-admins get a plain message, as the settings pages do;
 * the API enforces the same rule independently.
 */
export function SystemLayout({ children }: { children: ReactNode }) {
  const { data: me } = useMe()
  if (!me) return null
  if (me.role !== 'ADMIN') {
    return (
      <main className="mx-auto max-w-xl p-6">
        <h1 className="text-xl font-semibold text-text">System</h1>
        <p className="mt-2 text-sm text-text-muted">Admins only.</p>
      </main>
    )
  }
  return (
    <main className="mx-auto flex max-w-3xl flex-col gap-4 p-6">
      <h1 className="text-xl font-semibold text-text">System</h1>
      <UpdateNotice />
      <nav className="flex gap-4 border-b border-border" data-testid="system-nav">
        {LINKS.map((link) => (
          <NavLink
            key={link.to}
            to={link.to}
            className={({ isActive }) =>
              cn(
                'border-b-2 px-1 pb-2 text-sm',
                isActive ? 'border-accent text-text' : 'border-transparent text-text-muted',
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
