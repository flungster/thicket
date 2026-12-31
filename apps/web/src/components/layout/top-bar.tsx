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
import { useRef, useState } from 'react'
import { useFavoriteToggle, useFavorites } from '../../features/favorites/api'
import { PresenceIndicator } from '../../features/presence/indicator'
import { usePageShare } from '../../features/sharing/api'
import { PublishDialog } from '../../features/sharing/publish-dialog'
import { usePage } from '../../features/pages/api'
import { useCanEdit, useSpaces } from '../../features/spaces/api'
import { useCreatePage, useDeletePage, useDuplicatePage } from '../../features/tree/api'
import { useConvertToCollection, useTurnBackIntoPage } from '../../features/collections/api'
import { MoveDialog } from '../../features/tree/move-dialog'
import { ExportDialog } from '../../features/importexport/export-dialog'
import { ImportDialog } from '../../features/importexport/import-dialog'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../ui/dialog'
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

/** The open page's Page-menu target, its dialogs and the rename-focus fix
 * (R9-F06). The desktop TopBar ⋯ and, on phones, the collapsed "More actions"
 * menu (R9-F20) both run against it, so the hooks live in one place. */
function usePageMenu(pageId: string | undefined) {
  const { data: page, isLoading } = usePage(pageId ?? '', { enabled: pageId !== undefined })
  const { data: spaces } = useSpaces()
  const { canEdit } = useCanEdit(page?.spaceId)
  const { pages: favorites } = useFavorites()
  const favoriteToggle = useFavoriteToggle()
  const createPage = useCreatePage()
  const deletePage = useDeletePage()
  const duplicatePage = useDuplicatePage()
  const convert = useConvertToCollection()
  const turnBack = useTurnBackIntoPage()
  const navigate = useNavigate()
  const { toast } = useToast()
  const [moving, setMoving] = useState(false)
  const [exporting, setExporting] = useState(false)
  const [importing, setImporting] = useState(false)
  const [confirmingBack, setConfirmingBack] = useState(false)
  // The rename field is shown once the menu has let go of focus, which would
  // otherwise return to the trigger and close it again (R9-F06, as tree.tsx).
  const renameChosen = useRef(false)

  if (pageId === undefined || isLoading || !page) return null

  const target: PageActionTarget = {
    page,
    canEdit,
    isFavorite: favorites.some((favorite) => favorite.id === page.id),
    ops: {
      notify: toast,
      createSubpage: () =>
        createPage.mutate(
          { spaceId: page.spaceId, parentId: page.id, title: 'Untitled' },
          {
            onSuccess: (created) => {
              toast('Page created', created.title)
              navigate(`/p/${created.id}`)
            },
            onError: () => toast('Could not create page'),
          },
        ),
      // The title field lives in the page screen; renaming focuses it once
      // the menu has closed and released focus (R9-F06).
      startRename: () => {
        renameChosen.current = true
      },
      openMove: () => setMoving(true),
      duplicatePage: () => duplicatePage.mutate(page.id),
      toggleFavorite: (favorite) => favoriteToggle.mutate({ pageId: page.id, favorite }),
      turnIntoCollection: () =>
        convert.mutate({ pageId: page.id }, { onError: () => toast('Could not convert page') }),
      turnBackIntoPage: () => setConfirmingBack(true),
      openHistory: () => requestHistoryOpen(),
      openExport: () => setExporting(true),
      openImport: () => setImporting(true),
      deletePage: () =>
        deletePage.mutate(page.id, {
          onSuccess: () => {
            const slug = spaces?.find((space) => space.id === page.spaceId)?.slug
            navigate(slug ? `/s/${slug}` : '/')
          },
          onError: () => toast('Could not delete page'),
        }),
    },
  }

  // FE§8.2: a menu with nothing in it renders no items and hides its trigger.
  const hasItems = resolveMenu(TOPBAR_PAGE_MENU, target, PAGE_ACTIONS).length > 0

  // Runs when the menu closes, before focus returns to its trigger.
  const afterMenuClose = (event: Event) => {
    if (!renameChosen.current) return
    renameChosen.current = false
    event.preventDefault()
    const input = document.querySelector<HTMLInputElement>('[data-testid="page-title"]')
    input?.focus()
    input?.select()
  }

  const dialogs = (
    <>
      {moving && <MoveDialog node={page} onClose={() => setMoving(false)} />}
      {exporting && (
        <ExportDialog
          target={{ kind: 'page', pageId: page.id }}
          onClose={() => setExporting(false)}
        />
      )}
      {importing && (
        <ImportDialog
          target={{ kind: 'page', pageId: page.id }}
          onClose={() => setImporting(false)}
        />
      )}
      <Dialog open={confirmingBack} onOpenChange={(open) => !open && setConfirmingBack(false)}>
        <DialogContent>
          <DialogTitle>Turn back into page?</DialogTitle>
          <DialogDescription>
            The schema and views are removed. The rows stay as subpages.
          </DialogDescription>
          <div className="mt-4 flex justify-end gap-2">
            <Button variant="ghost" onClick={() => setConfirmingBack(false)}>
              Cancel
            </Button>
            <Button
              variant="danger"
              data-testid="confirm-turn-back"
              onClick={() =>
                turnBack.mutate(
                  { pageId: page.id },
                  {
                    onSuccess: () => setConfirmingBack(false),
                    onError: () => toast('Could not turn the page back'),
                  },
                )
              }
            >
              Turn back into page
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  )

  return { page, target, afterMenuClose, hasItems, dialogs }
}

/** The TopBar ⋯ (FE§8.3 Page): the Page menu with History after Move to, run
 * against the open page; right click, Shift+F10 and long press open the same
 * menu. Phones carry these items in "More actions" instead (R9-F20, FE§3). */
function PageMenuButton({ menu }: { menu: NonNullable<ReturnType<typeof usePageMenu>> }) {
  const { target, afterMenuClose } = menu

  return (
    <>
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
      {menu.dialogs}
    </>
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
      {pageId !== undefined && publishOpen && (
        <PublishDialog pageId={pageId} onClose={() => setPublishOpen(false)} />
      )}
    </header>
  )
}
