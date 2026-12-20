import { Link } from 'react-router'
import { cn } from '../../lib/cn'
import { useSidebar } from './sidebar-context'

const navItems = [
  { to: '/search', label: 'Search' },
  { to: '/trash', label: 'Trash' },
  { to: '/settings/general', label: 'Settings' },
]

/** Sidebar placeholder: nav list; the page tree lands with M2. */
export function Sidebar() {
  const { open } = useSidebar()
  if (!open) return null

  return (
    <aside className="flex w-[260px] shrink-0 flex-col gap-1 border-r border-border bg-bg-subtle p-3">
      <div className="mb-2 flex items-center justify-between">
        <span className="text-sm font-semibold text-text">Thicket</span>
      </div>
      <nav className="flex flex-col gap-0.5">
        {navItems.map((item) => (
          <Link
            key={item.to}
            to={item.to}
            className={cn(
              'rounded-control px-2 py-1.5 text-sm text-text-muted',
              'hover:bg-bg-hover hover:text-text',
            )}
          >
            {item.label}
          </Link>
        ))}
      </nav>
      <div className="mt-4 text-xs text-text-muted">Spaces</div>
      <div className="px-2 py-1 text-sm text-text-muted">No spaces yet</div>
    </aside>
  )
}
