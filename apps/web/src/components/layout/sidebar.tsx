import { MoreHorizontal, Plus, Search, Star } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useLocation } from 'react-router'
import type { components } from '../../api/schema'
import { cn } from '../../lib/cn'
import { useMediaQuery } from '../../lib/use-media-query'
import { useSidebar } from './sidebar-context'
import { WorkspaceMenu } from './workspace-menu'
import { UserMenu } from '../../features/auth/components/user-menu'
import { Mark } from '../mark'
import { PageIcon } from '../page-icon'
import { requestSwitcherOpen } from '../../features/search/switcher-request'
import { formatShortcut } from '../../features/actions/shortcut'
import { useNewPageAction } from '../../features/pages/use-new-page-shortcut'
import { useSpaces } from '../../features/spaces/api'
import { CreateSpaceDialog } from '../../features/spaces/create-dialog'
import { SpaceRow } from '../../features/spaces/space-row'
import { SpaceTree } from '../../features/tree/tree'
import { usePage, useRecent } from '../../features/pages/api'
import { useFavorites, useFavoriteToggle } from '../../features/favorites/api'
import { useMe } from '../../features/auth/api'
import { useToast } from '../ui/toast'
import { Skeleton } from '../ui/skeleton'
import { Tooltip, TooltipContent, TooltipTrigger } from '../ui/tooltip'
import { ActionContextMenu } from '../../features/actions/action-context-menu'
import { ActionMenuItems } from '../../features/actions/action-menu-items'
import {
  FAVORITE_RECENT_MENU,
  PAGE_ACTIONS,
  resolveMenu,
  type PageActionTarget,
} from '../../features/actions/registry'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu'

type PageSummary = components['schemas']['PageSummary']

/**
 * The sidebar's pinned bottom navigation (FE§3.1): Trash for everyone,
 * Settings for admins (FE§8.5), then the user menu (FE§3.1). Search, New
 * page, Favorites, Recent and Spaces sit above.
 */
export function navItems(isAdmin: boolean) {
  return [
    { to: '/trash', label: 'Trash' },
    ...(isAdmin ? [{ to: '/settings/general', label: 'Settings' }] : []),
  ]
}

/**
 * Sidebar: static nav plus the spaces list with its page trees (FE§3).
 * Below 768 px it becomes an off-canvas drawer with a backdrop (FE§3
 * "Mobile"); any click inside the panel closes the drawer.
 */
export function Sidebar() {
  const { open, toggle } = useSidebar()
  const isMobile = useMediaQuery('(max-width: 767px)')
  if (!open) return null

  if (isMobile) {
    return (
      <>
        <div
          className="fixed inset-0 z-40 bg-bg/60 md:hidden"
          data-testid="sidebar-backdrop"
          onClick={toggle}
        />
        <aside
          className="fixed inset-y-0 left-0 z-50 flex w-[260px] flex-col overflow-hidden bg-bg-subtle p-3 md:hidden"
          data-testid="sidebar-drawer"
          onClick={(event) => {
            if ((event.target as HTMLElement).closest('a')) toggle()
          }}
        >
          <SidebarContent />
        </aside>
      </>
    )
  }

  return <DockedSidebar />
}

const MIN_WIDTH = 200
const MAX_WIDTH = 420
const WIDTH_KEY = 'thicket.sidebar.width'

const clampWidth = (width: number) => Math.min(MAX_WIDTH, Math.max(MIN_WIDTH, width))

/** The sidebar beside the content, resizable from its right edge (FE§3). */
function DockedSidebar() {
  const [width, setWidth] = useState(() =>
    clampWidth(Number(localStorage.getItem(WIDTH_KEY)) || 260),
  )
  const resize = (next: number) => {
    setWidth(clampWidth(next))
    localStorage.setItem(WIDTH_KEY, String(clampWidth(next)))
  }

  const onKeyDown = (event: React.KeyboardEvent) => {
    const next: Record<string, number> = {
      ArrowLeft: width - 10,
      ArrowRight: width + 10,
      Home: MIN_WIDTH,
      End: MAX_WIDTH,
    }
    if (next[event.key] === undefined) return
    event.preventDefault()
    resize(next[event.key] as number)
  }

  return (
    <div className="relative hidden shrink-0 md:flex" style={{ width }} data-testid="sidebar">
      <aside className="flex w-full flex-col overflow-hidden bg-bg-subtle p-3">
        <SidebarContent />
      </aside>
      <div
        role="separator"
        aria-label="Resize sidebar"
        aria-orientation="vertical"
        aria-valuenow={width}
        aria-valuemin={MIN_WIDTH}
        aria-valuemax={MAX_WIDTH}
        tabIndex={0}
        className="absolute inset-y-0 -right-1 z-10 w-2 cursor-col-resize hover:bg-border focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
        onKeyDown={onKeyDown}
        onPointerDown={(event) => {
          event.preventDefault()
          event.currentTarget.setPointerCapture(event.pointerId)
        }}
        onPointerMove={(event) => {
          // The sidebar starts at the left edge of the window.
          if (event.currentTarget.hasPointerCapture(event.pointerId)) resize(event.clientX)
        }}
      />
    </div>
  )
}

/** SidebarContent is the shared panel body for the docked and drawer modes.
 * Top to bottom (FE§3.1): mark and workspace menu, New page, Search with its
 * shortcut, Favorites, Recent, Spaces; the pinned nav at the bottom. */
function SidebarContent() {
  const me = useMe().data
  const items = navItems(me?.role === 'ADMIN')
  const { open, toggle } = useSidebar()
  const isMobile = useMediaQuery('(max-width: 767px)')
  const newPage = useNewPageAction()
  // In the drawer every action also closes it; docked there is nothing to
  // close, and toggle would only hide the sidebar.
  const closeDrawer = () => {
    if (isMobile && open) toggle()
  }
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="mb-2 flex items-center gap-1 px-1">
        <Mark className="h-6 w-6 shrink-0" />
        <WorkspaceMenu />
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto">
        {newPage.canCreate && (
          <button
            type="button"
            data-testid="new-page-button"
            onClick={() => {
              newPage.createRoot(closeDrawer)
            }}
            className="flex h-[34px] items-center gap-2 rounded-full border border-border bg-raised px-3 text-sm font-medium text-text hover:bg-bg-hover"
          >
            <Plus className="h-4 w-4 text-accent" aria-hidden />
            New page
          </button>
        )}
        <button
          type="button"
          onClick={() => {
            requestSwitcherOpen()
            closeDrawer()
          }}
          className="flex items-center gap-2 rounded-control px-2 py-1.5 text-sm text-text hover:bg-bg-hover"
        >
          <Search className="h-4 w-4 text-text-muted" aria-hidden />
          Search
          <span className="ml-auto font-mono text-xs text-text-muted">
            {formatShortcut('Mod-K')}
          </span>
        </button>
        <FavoritesList />
        <RecentList />
        <div className="mt-4 flex items-center justify-between px-2 text-xs text-text-muted">
          <span>Spaces</span>
          <CreateSpaceDialog />
        </div>
        <SpacesList />
      </div>
      <nav className="mt-auto flex shrink-0 flex-col gap-0.5 pt-2">
        {items.map((item) => (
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
        <UserMenu />
      </nav>
    </div>
  )
}

/** FavoritesList shows the favorited pages by favorite position (FE§3). */
function FavoritesList() {
  const { pages, isLoading } = useFavorites()
  if (isLoading || pages.length === 0) return null

  return (
    <div className="mt-4 flex flex-col" data-testid="favorites-list">
      <span className="flex items-center gap-1 px-2 text-xs text-text-muted">
        <Star className="h-3 w-3" aria-hidden />
        Favorites
      </span>
      {pages.map((page) => (
        <SidebarPageRow key={page.id} page={page} isFavorite />
      ))}
    </div>
  )
}

/** RecentList shows the five most recently viewed pages (FE§3). */
function RecentList() {
  const { pages, isLoading } = useRecent(5)
  if (isLoading || pages.length === 0) return null

  return (
    <div className="mt-4 flex flex-col" data-testid="recent-list">
      <span className="px-2 text-xs text-text-muted">Recent</span>
      {pages.map((page) => (
        <SidebarPageRow key={page.id} page={page} isFavorite={false} />
      ))}
    </div>
  )
}

/**
 * One row in the Favorites or Recent list, with the Favorite/Recent menu of
 * FE§8.3: right click, Shift+F10, long press and the `⋯` button open the
 * same list. Favorites are the caller's own shortcuts, so edit rights never
 * change this menu and canEdit filters nothing.
 */
function SidebarPageRow({ page, isFavorite }: { page: PageSummary; isFavorite: boolean }) {
  const { toast } = useToast()
  const favoriteToggle = useFavoriteToggle()
  // The menu only references FAVORITE_RECENT_MENU's actions; the rest of
  // PageActionOps exists because the target type demands it.
  const noop = () => {}
  const target: PageActionTarget = {
    page,
    canEdit: true,
    isFavorite,
    ops: {
      notify: toast,
      createSubpage: noop,
      startRename: noop,
      duplicatePage: noop,
      openMove: noop,
      toggleFavorite: (favorite) => favoriteToggle.mutate({ pageId: page.id, favorite }),
      turnIntoCollection: noop,
      turnBackIntoPage: noop,
      openExport: noop,
      openImport: noop,
      deletePage: noop,
      openHistory: noop,
      addProperty: noop,
    },
  }
  const menuEmpty = resolveMenu(FAVORITE_RECENT_MENU, target, PAGE_ACTIONS).length === 0

  return (
    <ActionContextMenu
      list={FAVORITE_RECENT_MENU}
      target={target}
      actions={PAGE_ACTIONS}
      triggerClassName="rounded-control"
    >
      <div className="group flex items-center gap-0.5 rounded-control pr-1 text-sm hover:bg-bg-hover">
        <Link
          to={`/p/${page.id}`}
          className="flex flex-1 items-center gap-1.5 truncate rounded-control px-2 py-1.5 text-text-muted group-hover:text-text"
        >
          <PageIcon icon={page.icon} isCollection={page.isCollection} />
          <span className="truncate">{page.title || 'Untitled'}</span>
        </Link>
        {!menuEmpty && (
          <span className="hidden shrink-0 group-focus-within:flex group-hover:flex has-[[data-state=open]]:flex">
            <DropdownMenu>
              <Tooltip>
                <TooltipTrigger asChild>
                  <DropdownMenuTrigger
                    className="rounded px-1 text-text-muted hover:text-text"
                    aria-label={`Actions for ${page.title || 'Untitled'}`}
                  >
                    <MoreHorizontal className="h-4 w-4" aria-hidden />
                  </DropdownMenuTrigger>
                </TooltipTrigger>
                <TooltipContent>{`Actions for ${page.title || 'Untitled'}`}</TooltipContent>
              </Tooltip>
              <DropdownMenuContent align="end">
                <ActionMenuItems
                  list={FAVORITE_RECENT_MENU}
                  target={target}
                  actions={PAGE_ACTIONS}
                  item={DropdownMenuItem}
                  separator={DropdownMenuSeparator}
                />
              </DropdownMenuContent>
            </DropdownMenu>
          </span>
        )}
      </div>
    </ActionContextMenu>
  )
}

/**
 * SpacesList renders every visible space. Only the space the route is in —
 * the `/s/` space, or the open page's space — keeps its tree expanded, so a
 * workspace with many spaces mounts one tree instead of one per space
 * (Q-035). The choice sticks until another space takes over; manual toggles
 * always win.
 */
function SpacesList() {
  const { data: spaces, isLoading } = useSpaces()
  const location = useLocation()
  const [overrides, setOverrides] = useState<ReadonlyMap<string, boolean>>(new Map())
  const [openSpaceId, setOpenSpaceId] = useState<string | undefined>()

  const slug = /^\/s\/([^/]+)/.exec(location.pathname)?.[1]
  const openPageId = /^\/p\/([^/]+)/.exec(location.pathname)?.[1]
  const { data: openPage } = usePage(openPageId ?? '', {
    enabled: openPageId !== undefined,
  })
  const routeSpaceId = slug ? spaces?.find((space) => space.slug === slug)?.id : openPage?.spaceId
  useEffect(() => {
    if (routeSpaceId) setOpenSpaceId(routeSpaceId)
  }, [routeSpaceId])

  if (isLoading) return <Skeleton className="px-2 py-1" />
  if (!spaces || spaces.length === 0) {
    return <p className="px-2 py-1 text-sm text-text-muted">No spaces yet</p>
  }

  return (
    <div className="flex flex-col" data-testid="spaces-list">
      {spaces.map((space) => {
        const active = location.pathname === `/s/${space.slug}`
        const isCollapsed = overrides.get(space.id) ?? space.id !== openSpaceId
        return (
          <SpaceRow
            key={space.id}
            space={space}
            active={active}
            isCollapsed={isCollapsed}
            onToggle={() =>
              setOverrides((prev) => {
                const next = new Map(prev)
                next.set(space.id, !isCollapsed)
                return next
              })
            }
          >
            <div className="ml-3">
              <SpaceTree spaceId={space.id} />
            </div>
          </SpaceRow>
        )
      })}
    </div>
  )
}
