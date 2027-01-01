import { Menu, MoreHorizontal, Star } from 'lucide-react'
import { Button } from '../ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu'
import { UserMenu, UserMenuItems } from '../../features/auth/components/user-menu'
import { BreadcrumbTrail } from './breadcrumbs'
import { useTheme, type Theme } from './theme'
import { useSidebar } from './sidebar-context'
import { useMediaQuery } from '../../lib/use-media-query'
import { useSaveStatus } from '../../features/pages/save-status'
import { requestHistoryOpen } from '../../features/pages/history-request'
import { useParams, useNavigate } from 'react-router'
import { useState } from 'react'
import { useFavoriteToggle, useFavorites } from '../../features/favorites/api'
import { PresenceIndicator } from '../../features/presence/indicator'
import { usePageShare } from '../../features/sharing/api'
import { PublishDialog } from '../../features/sharing/publish-dialog'
import { usePage } from '../../features/pages/api'
import { useCanEdit, useSpaces } from '../../features/spaces/api'
import { useCreatePage } from '../../features/tree/api'
import { usePageMenuActions } from '../../features/tree/page-menu'
import { useToast } from '../ui/toast'
import { ActionContextMenu } from '../../features/actions/action-context-menu'
import { ActionMenuItems } from '../../features/actions/action-menu-items'
import {
  PAGE_ACTIONS,
  TOPBAR_PAGE_MENU,
  resolveMenu,
  type PageActionTarget,
} from '../../features/actions/registry'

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

/** The open page's Page-menu target and its dialogs. The desktop TopBar ⋯
 *  and, on phones, the collapsed "More actions" menu (R9-F20) both run against
 *  it, so the hooks live in one place; its state and ops are shared with the
 *  tree rows (R9-F27). */
function usePageMenu(pageId: string | undefined) {
  const { data: page, isLoading } = usePage(pageId ?? '', { enabled: pageId !== undefined })
  const { data: spaces } = useSpaces()
  const navigate = useNavigate()
  const createPage = useCreatePage()

  const { canEdit } = useCanEdit(page?.spaceId)
  const { pages: favorites } = useFavorites()
  const { toast } = useToast()

  // The shared menu state and ops (R9-F27); page is null until the query loads,
  // in which case TopBar renders no menu and none of these are reached. The tree
  // rows keep the hook's defaults for createSubpage, onDeleted and History: it
  // expands its branch instead of navigating there, never leaves the space root
  // after a delete, and has no History item (FE§8.3). performRename moves the
  // rename-focus fix here: in the tree it opens the row's field, on this page
  // screen it focuses the title (R9-F06).
  const actions = usePageMenuActions({
    page: page ?? null,
    createSubpage: () => {
      if (!page) return
      createPage.mutate(
        { spaceId: page.spaceId, parentId: page.id, title: 'Untitled' },
        {
          onSuccess: (created) => {
            toast('Page created', created.title)
            navigate(`/p/${created.id}`)
          },
          onError: () => toast('Could not create page'),
        },
      )
    },
    performRename: () => {
      const input = document.querySelector<HTMLInputElement>('[data-testid="page-title"]')
      input?.focus()
      input?.select()
    },
    onDeleted: () => {
      if (!page) return
      const slug = spaces?.find((space) => space.id === page.spaceId)?.slug
      navigate(slug ? `/s/${slug}` : '/')
    },
    openHistory: () => requestHistoryOpen(),
  })

  if (pageId === undefined || isLoading || !page) return null

  const target: PageActionTarget = {
    page,
    canEdit,
    isFavorite: favorites.some((favorite) => favorite.id === page.id),
    ops: actions.ops,
  }

  // FE§8.2: a menu with nothing in it renders no items and hides its trigger.
  const hasItems = resolveMenu(TOPBAR_PAGE_MENU, target, PAGE_ACTIONS).length > 0

  return {
    page,
    target,
    afterMenuClose: actions.afterMenuClose,
    hasItems,
    dialogs: actions.dialogs,
  }
}

/** The TopBar ⋯ (FE§8.3 Page): the Page menu with History after Move to, run
 * against the open page; right click, Shift+F10 and long press open the same
 * menu. Phones carry these items in "More actions" instead (R9-F20, FE§3). */
function PageMenuButton({ menu }: { menu: NonNullable<ReturnType<typeof usePageMenu>> }) {
  const { target, afterMenuClose } = menu

  return (
    <ActionContextMenu
      list={TOPBAR_PAGE_MENU}
      target={target}
      actions={PAGE_ACTIONS}
      triggerClassName="inline-flex"
      onAfterClose={afterMenuClose}
    >
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" aria-label="Page actions" data-testid="page-menu-button">
            <MoreHorizontal className="h-4 w-4" aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" onCloseAutoFocus={afterMenuClose}>
          <ActionMenuItems
            list={TOPBAR_PAGE_MENU}
            target={target}
            actions={PAGE_ACTIONS}
            item={DropdownMenuItem}
            separator={DropdownMenuSeparator}
          />
        </DropdownMenuContent>
      </DropdownMenu>
    </ActionContextMenu>
  )
}

/** The Page menu inside the phone's collapsed ⋯ (R9-F20): at 375px a second
 * TopBar button does not fit, so its items join "More actions" (FE§3). */
function MobilePageActions({ menu }: { menu: ReturnType<typeof usePageMenu> }) {
  if (!menu || !menu.hasItems) return null
  return (
    <>
      <DropdownMenuSeparator />
      <ActionMenuItems
        list={TOPBAR_PAGE_MENU}
        target={menu.target}
        actions={PAGE_ACTIONS}
        item={DropdownMenuItem}
        separator={DropdownMenuSeparator}
      />
    </>
  )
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
  // One target serves both menu surfaces (R9-F20): the desktop ⋯ button and,
  // on phones, the collapsed "More actions" menu.
  const pageMenu = usePageMenu(pageId)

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
      {!isMobile && pageMenu?.hasItems ? <PageMenuButton menu={pageMenu} /> : null}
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
          <DropdownMenuContent align="end" onCloseAutoFocus={pageMenu?.afterMenuClose}>
            {canShare && (
              <DropdownMenuItem
                data-testid="publish-menu-item"
                onSelect={() => setPublishOpen(true)}
              >
                Publish
              </DropdownMenuItem>
            )}
            <MobilePageActions menu={pageMenu} />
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
      {/* Once for both layouts: each menu only opens them (R9-F36). */}
      {pageMenu?.dialogs}
      {pageId !== undefined && publishOpen && (
        <PublishDialog pageId={pageId} onClose={() => setPublishOpen(false)} />
      )}
    </header>
  )
}
