import { Check, ChevronDown } from 'lucide-react'
import { Link, useNavigate } from 'react-router'
import { Button } from '../../../components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '../../../components/ui/dropdown-menu'
import { useTheme, type Theme } from '../../../components/layout/theme'
import { useLogout, useMe } from '../api'

const themes: Theme[] = ['dark', 'light', 'system']
const themeLabels: Record<Theme, string> = { dark: 'Dark', light: 'Light', system: 'System' }

/** UserMenu: the signed-in user at the bottom of the sidebar (FE§3.1):
 * Profile, the theme choice with the current one marked, and Log out. The
 * phone's ⋯ menu no longer carries these; the drawer does. */
export function UserMenu() {
  const { data: me } = useMe()
  const { theme, setTheme } = useTheme()
  const navigate = useNavigate()
  const logout = useLogout(() => navigate('/login', { replace: true }))

  if (!me) return null

  return (
    // The display name is the accessible name; an aria-label that does not
    // contain the visible text fails axe label-content-name-mismatch
    // (M7-T07).
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          className="flex w-full items-center justify-start gap-1"
          data-testid="user-menu"
        >
          <span className="truncate">{me.displayName}</span>
          <ChevronDown className="h-3.5 w-3.5 shrink-0 text-text-muted" aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start">
        <DropdownMenuItem asChild>
          <Link to="/settings/profile">Profile</Link>
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        {themes.map((t) => (
          <DropdownMenuItem key={t} onSelect={() => setTheme(t)} data-testid={`theme-${t}`}>
            {themeLabels[t]}
            {theme === t && <Check className="ml-auto h-3.5 w-3.5 text-accent" aria-hidden />}
          </DropdownMenuItem>
        ))}
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={() => logout.mutate()}>Log out</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
