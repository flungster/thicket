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
  const logout = useLogout()
  const navigate = useNavigate()
  return (
    <>
      <DropdownMenuItem asChild>
        <Link to="/settings/profile">Profile</Link>
      </DropdownMenuItem>
      <DropdownMenuItem
        onSelect={() => {
          logout.mutate(undefined, {
            onSettled: () => navigate('/login', { replace: true }),
          })
        }}
      >
        Log out
      </DropdownMenuItem>
    </>
  )
}

/** UserMenu: the signed-in user's name in the TopBar, with profile and logout. */
export function UserMenu() {
  const { data: me } = useMe()

  if (!me) return null

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" aria-label="Account" data-testid="user-menu">
          {me.displayName}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <UserMenuItems />
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
