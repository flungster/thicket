import { Command } from 'cmdk'
import { useEffect, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { useQueryClient } from '@tanstack/react-query'
import { queryKeys } from '../../../api/query-key'
import { useSpaces, useCanEdit, useSpaceRecent } from '../../spaces/api'
import { usePage, useRecent } from '../../pages/api'
import { useCreatePage, useDuplicatePage } from '../../tree/api'
import { requestHistoryOpen } from '../../pages/history-request'
import { useSwitcherRequest, useSwitcherScope } from '../switcher-request'
import { useSuggest } from '../api'
import {
  resolveMenu,
  PALETTE_ACTIONS,
  PALETTE_MENU,
  type PaletteActionTarget,
} from '../../actions/registry'
import { useToast } from '../../../components/ui/toast'
import { PageIcon } from '../../../components/page-icon'
import { MoveDialog } from '../../tree/move-dialog'
import { ExportDialog } from '../../importexport/export-dialog'
import { PublishDialog } from '../../sharing/publish-dialog'
import { usePageShare } from '../../sharing/api'

/**
 * QuickSwitcher is the ⌘K/⌘P palette (frontend.md §5): pages by title via
 * GET /pages/suggest, recent pages when the input is empty, plus the
 * "Search for '…'" and "New page" actions. On a page route it also offers
 * the current page's actions (FE§8.5): Move to, Duplicate, Export, History,
 * Publish — viewers never see the edit ones (FE§8.2).
 */
export function QuickSwitcher() {
  const [open, setOpen] = useState(false)
  const navigate = useNavigate()
  const location = useLocation()
  const qc = useQueryClient()
  const [value, setValue] = useState('')
  const createPage = useCreatePage()
  const { toast } = useToast()

  // The current page, when the route is one (FE§8.5 palette actions).
  const pageId = location.pathname.match(/^\/p\/([^/]+)/)?.[1]
  const { data: page } = usePage(pageId ?? '', { enabled: pageId !== undefined })
  const { canEdit } = useCanEdit(page?.spaceId)
  const duplicatePage = useDuplicatePage()
  const { isLoading: shareLoading, isError: shareError } = usePageShare(pageId)
  const canPublish = pageId !== undefined && !shareLoading && !shareError
  const [moving, setMoving] = useState(false)
  const [exporting, setExporting] = useState(false)
  const [publishing, setPublishing] = useState(false)

  // ⌘K / ⌘P toggles the palette (frontend.md §5).
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (
        (e.metaKey || e.ctrlKey) &&
        (e.key === 'k' || e.key === 'K' || e.key === 'p' || e.key === 'P')
      ) {
        e.preventDefault()
        setOpen((o) => !o)
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [])

  // The sidebar's Search row and a space home's find field ask for the
  // palette through a module store (FE§3.1, §3.2); only a change after mount
  // opens it. The request may carry a space the palette limits itself to.
  const switcherRequest = useSwitcherRequest()
  const switcherScope = useSwitcherScope()
  const [scopedSpaceId, setScopedSpaceId] = useState<string | undefined>(undefined)
  const prevSwitcherRequest = useRef(switcherRequest)
  useEffect(() => {
    if (switcherRequest === prevSwitcherRequest.current) return
    prevSwitcherRequest.current = switcherRequest
    setScopedSpaceId(switcherScope)
    setOpen(true)
  }, [switcherRequest, switcherScope])

  const q = value.trim()
  const { data: suggestions } = useSuggest(q, 10, scopedSpaceId)
  // Limited to a space, its own recent pages stand in for the caller's.
  const { pages: viewed } = useRecent(5)
  const { data: spaceRecent } = useSpaceRecent(scopedSpaceId)
  const recent = scopedSpaceId ? (spaceRecent ?? []).map((item) => item.page) : viewed

  // cmdk auto-selects only at first item registration; our results arrive
  // async, so whenever a result set renders we drive cmdk's public Home
  // binding ourselves: the top hit is the highlighted default.
  const rootRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    rootRef.current?.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'Home', cancelable: true, bubbles: true }),
    )
  }, [open, suggestions, viewed, spaceRecent])

  // "New page" creates in the current page's space when we know it, the
  // current space's otherwise, and the first readable space as a last resort.
  const { data: spaces } = useSpaces()
  const spaceId = (() => {
    const pageMatch = location.pathname.match(/^\/p\/([^/]+)/)
    if (pageMatch) {
      const cached = qc.getQueryData<{ spaceId: string }>(queryKeys.page(pageMatch[1]))
      if (cached) return cached.spaceId
    }
    const slugMatch = location.pathname.match(/^\/s\/([^/]+)/)
    if (slugMatch && spaces) {
      const space = spaces.find((s) => s.slug === slugMatch[1])
      if (space) return space.id
    }
    return spaces?.[0]?.id ?? ''
  })()

  // FE§8.5: the current page's palette actions come from PALETTE_ACTIONS in
  // the app registry (FE§8.1); this screen only supplies ops and rights.
  const paletteTarget: PaletteActionTarget = {
    pageId: page?.id ?? '',
    canEdit,
    canPublish,
    ops: {
      openMove: () => setMoving(true),
      duplicatePage: (id) => {
        void duplicatePage.mutate(id)
      },
      openExport: () => setExporting(true),
      openHistory: requestHistoryOpen,
      openPublish: () => setPublishing(true),
    },
  }

  const close = () => {
    setOpen(false)
    setValue('')
    setScopedSpaceId(undefined)
  }
  const openPage = (id: string) => {
    close()
    navigate(`/p/${id}`)
  }

  const createNewPage = () => {
    const target = spaceId || undefined
    if (!target) return
    createPage.mutate(
      { spaceId: target, title: q || 'Untitled' },
      {
        onSuccess: (page) => openPage(page.id),
        onError: () => toast('Could not create page'),
      },
    )
  }

  // The dialogs live outside Command.Dialog: cmdk unmounts its children
  // while the palette is closed.
  return (
    <>
      <Command.Dialog
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          if (!next) {
            setValue('')
            setScopedSpaceId(undefined)
          }
        }}
        label="Quick switcher"
        // The suggest endpoint already ranks and filters; cmdk's client-side
        // filter would hide the server's results (item values are ids).
        shouldFilter={false}
        ref={rootRef}
      >
        <div className="fixed inset-0 bg-scrim" />
        <div
          className="fixed left-1/2 top-[14%] z-50 w-full max-w-[560px] -translate-x-1/2 overflow-hidden rounded-dialog border border-border-strong bg-raised shadow-float"
          data-testid="quick-switcher"
        >
          <Command.Input
            value={value}
            onValueChange={setValue}
            placeholder="Search pages…"
            aria-label="Search pages"
            className="w-full border-b border-border bg-transparent px-3 py-2.5 text-sm text-text outline-none placeholder:text-text-muted focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent"
          />
          <Command.List className="max-h-80 overflow-y-auto p-1">
            <Command.Empty className="px-2 py-6 text-center text-sm text-text-muted">
              No results.
            </Command.Empty>

            {q === '' && recent.length > 0 && (
              <Command.Group
                heading="Recent"
                className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1 text-xs text-text-muted"
              >
                {recent.map((page) => (
                  <Command.Item
                    key={page.id}
                    value={`recent-${page.id}`}
                    onSelect={() => openPage(page.id)}
                    className="flex cursor-pointer items-center gap-1.5 rounded-control px-2 py-1.5 text-sm text-text data-[selected=true]:bg-accent-soft"
                  >
                    <PageIcon icon={page.icon} isCollection={page.isCollection} />
                    <span className="truncate">{page.title || 'Untitled'}</span>
                  </Command.Item>
                ))}
              </Command.Group>
            )}

            {q !== '' && (suggestions ?? []).length > 0 && (
              <Command.Group
                heading="Pages"
                className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1 text-xs text-text-muted"
              >
                {(suggestions ?? []).map((page) => (
                  <Command.Item
                    key={page.id}
                    value={`page-${page.id}`}
                    onSelect={() => openPage(page.id)}
                    className="flex cursor-pointer items-center gap-1.5 rounded-control px-2 py-1.5 text-sm text-text data-[selected=true]:bg-accent-soft"
                  >
                    <PageIcon icon={page.icon} isCollection={page.isCollection} />
                    <span className="truncate">{page.title || 'Untitled'}</span>
                  </Command.Item>
                ))}
              </Command.Group>
            )}

            <Command.Group
              heading="Actions"
              className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1 text-xs text-text-muted"
            >
              {q !== '' && (
                <Command.Item
                  value="action-search"
                  onSelect={() => {
                    close()
                    const scope = scopedSpaceId ? `&spaceId=${scopedSpaceId}` : ''
                    navigate(`/search?q=${encodeURIComponent(q)}${scope}`)
                  }}
                  className="cursor-pointer rounded-control px-2 py-1.5 text-sm text-text-muted data-[selected=true]:bg-accent-soft"
                >
                  Search for “{q}”
                </Command.Item>
              )}
              {spaceId !== '' && (
                <Command.Item
                  value="action-new-page"
                  onSelect={createNewPage}
                  className="cursor-pointer rounded-control px-2 py-1.5 text-sm text-text-muted data-[selected=true]:bg-accent-soft"
                >
                  {q === '' ? 'New page' : `New page “${q}”`}
                </Command.Item>
              )}
              {/* FE§8.5: the current page's actions, resolved from PALETTE_MENU
                (FE§8.1). Viewers never see the edit ones (FE§8.2); Publish
                follows the TopBar's share gate via canPublish. */}
              {page &&
                resolveMenu(PALETTE_MENU, paletteTarget, PALETTE_ACTIONS).map((entry) =>
                  entry.kind === 'separator' ? null : (
                    <Command.Item
                      key={entry.action.id}
                      value={`action-${entry.action.id}`}
                      onSelect={() => {
                        close()
                        entry.action.run(paletteTarget)
                      }}
                      className="cursor-pointer rounded-control px-2 py-1.5 text-sm text-text-muted data-[selected=true]:bg-accent-soft"
                    >
                      {entry.action.label}
                    </Command.Item>
                  ),
                )}
            </Command.Group>
          </Command.List>
          {/* FE§4: the footer of key hints, in mono. */}
          <div className="border-border text-text-muted flex items-center gap-3 border-t px-3 py-1.5 font-mono text-xs">
            <span>↑↓ move</span>
            <span>↵ open</span>
            <span>esc close</span>
          </div>
        </div>
      </Command.Dialog>
      {page && moving && <MoveDialog node={page} onClose={() => setMoving(false)} />}
      {page && exporting && (
        <ExportDialog
          target={{ kind: 'page', pageId: page.id }}
          onClose={() => setExporting(false)}
        />
      )}
      {page && publishing && (
        <PublishDialog pageId={page.id} onClose={() => setPublishing(false)} />
      )}
    </>
  )
}
