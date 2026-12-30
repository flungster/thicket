import { ChevronDown } from 'lucide-react'
import { Link } from 'react-router'
import { useMe } from '../../features/auth/api'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu'

/** "Workspace ▾" (chevron icon) at the top of the sidebar (FE§3). */
export function WorkspaceMenu() {
  const me = useMe().data
  const isAdmin = me?.role === 'ADMIN'
  const items = [
    { to: '/', label: 'Home' },
    { to: '/settings/profile', label: 'Profile' },
    ...(isAdmin ? [{ to: '/settings/general', label: 'Settings' }] : []),
  ]
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        className="inline-flex max-w-full items-center gap-1 truncate rounded-control px-2 py-1 text-sm font-semibold text-text hover:bg-bg-hover"
        data-testid="workspace-menu"
      >
        {me?.workspaceName ?? 'Thicket'}
        <ChevronDown className="h-3.5 w-3.5" aria-hidden />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start">
        {items.map((item) => (
          <DropdownMenuItem key={item.to} asChild>
            <Link to={item.to}>{item.label}</Link>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
