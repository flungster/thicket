import { Link } from 'react-router'
import { useMe } from '../../features/auth/api'
import { useSettings } from '../../features/settings/api'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu'

/** "Workspace ▾" at the top of the sidebar (FE§3). */
export function WorkspaceMenu() {
  const isAdmin = useMe().data?.role === 'ADMIN'
  // Only admins may read settings; others see the product name (Q-020).
  const name = useSettings(isAdmin).data?.['workspace.name']
  const items = [
    { to: '/', label: 'Home' },
    { to: '/settings/profile', label: 'Profile' },
    ...(isAdmin ? [{ to: '/settings/general', label: 'Settings' }] : []),
  ]
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        className="max-w-full truncate rounded-control px-2 py-1 text-sm font-semibold text-text hover:bg-bg-hover"
        data-testid="workspace-menu"
      >
        {typeof name === 'string' ? name : 'Thicket'} ▾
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
