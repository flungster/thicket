import { Command } from 'cmdk'
import { useEffect, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { useQueryClient } from '@tanstack/react-query'
import { queryKeys } from '../../../api/query-key'
import { useSpaces } from '../../spaces/api'
import { useRecent } from '../../pages/api'
import { useCreatePage } from '../../tree/api'
import { useSuggest } from '../api'
import { useToast } from '../../../components/ui/toast'

/**
 * QuickSwitcher is the ⌘K/⌘P palette (frontend.md §5): pages by title via
 * GET /pages/suggest, recent pages when the input is empty, plus the
 * "Search for '…'" and "New page" actions.
 */
export function QuickSwitcher() {
  const [open, setOpen] = useState(false)
  const navigate = useNavigate()
  const location = useLocation()
  const qc = useQueryClient()
  const [value, setValue] = useState('')
  const createPage = useCreatePage()
  const { toast } = useToast()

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

  const q = value.trim()
  const { data: suggestions } = useSuggest(q)
  const { pages: recent } = useRecent(5)

  // cmdk auto-selects only at first item registration; our results arrive
  // async, so whenever a result set renders we drive cmdk's public Home
  // binding ourselves: the top hit is the highlighted default.
  const rootRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    rootRef.current?.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'Home', cancelable: true, bubbles: true }),
    )
  }, [open, suggestions, recent])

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

  const close = () => {
    setOpen(false)
    setValue('')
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

  return (
    <Command.Dialog
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) setValue('')
      }}
      label="Quick switcher"
      // The suggest endpoint already ranks and filters; cmdk's client-side
      // filter would hide the server's results (item values are ids).
      shouldFilter={false}
      ref={rootRef}
    >
      <div className="fixed inset-0 bg-black/40" />
      <div
        className="fixed left-1/2 top-[20%] z-50 w-full max-w-lg -translate-x-1/2 overflow-hidden rounded-dialog border border-border bg-bg shadow-lg"
        data-testid="quick-switcher"
      >
        <Command.Input
          value={value}
          onValueChange={setValue}
          placeholder="Search pages…"
          aria-label="Search pages"
          className="w-full border-b border-border bg-bg px-3 py-2.5 text-sm text-text outline-none placeholder:text-text-muted focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent"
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
                  className="cursor-pointer rounded-control px-2 py-1.5 text-sm text-text data-[selected=true]:bg-bg-hover"
                >
                  {page.title || 'Untitled'}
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
                  className="cursor-pointer rounded-control px-2 py-1.5 text-sm text-text data-[selected=true]:bg-bg-hover"
                >
                  {page.title || 'Untitled'}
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
                  navigate(`/search?q=${encodeURIComponent(q)}`)
                }}
                className="cursor-pointer rounded-control px-2 py-1.5 text-sm text-text-muted data-[selected=true]:bg-bg-hover"
              >
                Search for “{q}”
              </Command.Item>
            )}
            {spaceId !== '' && (
              <Command.Item
                value="action-new-page"
                onSelect={createNewPage}
                className="cursor-pointer rounded-control px-2 py-1.5 text-sm text-text-muted data-[selected=true]:bg-bg-hover"
              >
                {q === '' ? 'New page' : `New page “${q}”`}
              </Command.Item>
            )}
          </Command.Group>
        </Command.List>
      </div>
    </Command.Dialog>
  )
}
