import { Menu, MoreHorizontal, Star } from 'lucide-react'
import { Button } from '../ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu'
import { UserMenu, UserMenuItems } from '../../features/auth/components/user-menu'
import { BreadcrumbTrail } from './breadcrumbs'
import { useTheme, type Theme } from './theme'
import { useSidebar } from './sidebar-context'
import { useMediaQuery } from '../../lib/use-media-query'
import { useSaveStatus } from '../../features/pages/save-status'
import { useParams } from 'react-router'
import { useState } from 'react'
import { useFavoriteToggle, useFavorites } from '../../features/favorites/api'
import { PresenceIndicator } from '../../features/presence/indicator'
import { usePageShare } from '../../features/sharing/api'
import { PublishDialog } from '../../features/sharing/publish-dialog'

const themes: Theme[] = ['system', 'light', 'dark']

/**
 * FavoriteStar toggles the current page's favorite state (M2-T09b). It
 * only renders on a page route; the starred state comes from the shared
 * favorites query the sidebar also reads.
 */
function FavoriteStar() {
  const { pageId } = useParams<{ pageId: string }>()
  const { pages } = useFavorites()
  const toggle = useFavoriteToggle()
  if (!pageId) return null
  const favorite = pages.some((page) => page.id === pageId)
  return (
    <button
      type="button"
      data-testid="favorite-toggle"
      aria-label={favorite ? 'Unfavorite' : 'Favorite'}
      aria-pressed={favorite}
      className="px-1 text-base text-text-muted hover:text-text"
      disabled={toggle.isPending}
      onClick={() => toggle.mutate({ pageId, favorite: !favorite })}
    >
      <Star className={cnStar(favorite)} aria-hidden />
    </button>
  )
}

/** Filled star when the page is a favorite, outline otherwise (V1.1-T01a). */
function cnStar(favorite: boolean) {
  return favorite ? 'h-4 w-4 fill-current text-accent' : 'h-4 w-4'
}

const statusLabels: Record<string, string> = {
  saving: 'Saving…',
  saved: 'Saved',
  offline: 'Offline — retrying',
  conflict: 'Conflict',
}

/** Autosave status shown in the TopBar (frontend.md §6). */
export function SaveStatusIndicator() {
  const status = useSaveStatus()
  if (status === 'idle') return null
  return (
    <span data-testid="save-status" className="text-xs text-text-muted">
      {statusLabels[status]}
    </span>
  )
}

/** TopBar: 48px, sidebar toggle + breadcrumb slot on the left, actions on
 * the right. Below 768 px the actions collapse into a ⋯ menu (FE§3). */
export function TopBar() {
  const { theme, setTheme } = useTheme()
  const { toggle } = useSidebar()
  const isMobile = useMediaQuery('(max-width: 767px)')
  const { pageId } = useParams<{ pageId: string }>()

  // FE§3: Share opens a menu with a Publish tab on page routes the user may
  // publish. The share query is the gate: readers get 403 and strangers 404,
  // so an error hides the menu.
  const { isLoading, isError } = usePageShare(pageId)
  const canShare = pageId !== undefined && !isLoading && !isError
  const [publishOpen, setPublishOpen] = useState(false)

  return (
    <header className="flex h-12 shrink-0 items-center gap-2 border-b border-border bg-bg px-3">
      <Button variant="ghost" onClick={toggle} aria-label="Toggle sidebar">
        <Menu className="h-4 w-4" aria-hidden />
      </Button>
      <BreadcrumbTrail />
      <div className="flex-1" />
      <PresenceIndicator />
      <FavoriteStar />
      <SaveStatusIndicator />
      {isMobile ? (
        // FE§3: on a phone the actions collapse into ⋯ — theme and the
        // account actions join the menu instead of crowding the bar.
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" aria-label="More actions">
              <MoreHorizontal className="h-4 w-4" aria-hidden />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {canShare && (
              <DropdownMenuItem
                data-testid="publish-menu-item"
                onSelect={() => setPublishOpen(true)}
              >
                Publish
              </DropdownMenuItem>
            )}
            {themes.map((t) => (
              <DropdownMenuItem key={t} onSelect={() => setTheme(t)}>
                Theme: {t}
              </DropdownMenuItem>
            ))}
            <UserMenuItems />
          </DropdownMenuContent>
        </DropdownMenu>
      ) : (
        <>
          {canShare && (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="ghost" aria-label="Share">
                  Share
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem
                  data-testid="publish-menu-item"
                  onSelect={() => setPublishOpen(true)}
                >
                  Publish
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          )}
          <DropdownMenu>
            {/* No aria-label: the visible text is the accessible name
                (axe label-content-name-mismatch, M7-T07), and it starts with
                "Theme" so the mobile spec's getByLabel still matches. */}
            <DropdownMenuTrigger asChild>
              <Button variant="ghost">Theme: {theme}</Button>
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
        </>
      )}
      {pageId !== undefined && publishOpen && (
        <PublishDialog pageId={pageId} onClose={() => setPublishOpen(false)} />
      )}
    </header>
  )
}
