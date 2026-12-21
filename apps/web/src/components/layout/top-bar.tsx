import { Button } from '../ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu'
import { UserMenu } from '../../features/auth/components/user-menu'
import { useTheme, type Theme } from './theme'
import { useSidebar } from './sidebar-context'

const themes: Theme[] = ['system', 'light', 'dark']

/** TopBar: 48px, sidebar toggle + breadcrumb slot on the left, theme on the right. */
export function TopBar() {
  const { theme, setTheme } = useTheme()
  const { toggle } = useSidebar()

  return (
    <header className="flex h-12 shrink-0 items-center gap-2 border-b border-border bg-bg px-3">
      <Button variant="ghost" onClick={toggle} aria-label="Toggle sidebar">
        ☰
      </Button>
      <div className="text-sm text-text-muted" data-testid="breadcrumb">
        Thicket
      </div>
      <div className="flex-1" />
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" aria-label="Theme">
            Theme: {theme}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {themes.map((t) => (
            <DropdownMenuItem key={t} onSelect={() => setTheme(t)}>
              {t}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <UserMenu />
    </header>
  )
}
