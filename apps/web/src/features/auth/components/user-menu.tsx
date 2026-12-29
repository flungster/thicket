import { Link, useNavigate } from 'react-router'
import { Button } from '../../../components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../../../components/ui/dropdown-menu'
import { useLogout, useMe } from '../api'

/** UserMenuItems are the account actions; the TopBar's mobile ⋯ menu reuses
 * them so a phone viewport collapses them with the other actions (FE§3). */
export function UserMenuItems() {
  const navigate = useNavigate()
  const logout = useLogout(() => navigate('/login', { replace: true }))
  return (
    <>
      <DropdownMenuItem asChild>
        <Link to="/settings/profile">Profile</Link>
      </DropdownMenuItem>
      <DropdownMenuItem onSelect={() => logout.mutate()}>Log out</DropdownMenuItem>
    </>
  )
}

/** UserMenu: the signed-in user's name in the TopBar, with profile and logout. */
export function UserMenu() {
  const { data: me } = useMe()

  if (!me) return null

  return (
    // The display name is the accessible name; an aria-label that does not
    // contain the visible text fails axe label-content-name-mismatch
    // (M7-T07).
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" data-testid="user-menu">
          {me.displayName}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <UserMenuItems />
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
