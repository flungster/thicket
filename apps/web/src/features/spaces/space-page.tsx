import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { useBreadcrumbs } from '../../components/layout/breadcrumbs'
import { PageIcon } from '../../components/page-icon'
import { IconTip } from '../../components/ui/tooltip'
import { useMe } from '../auth/api'
import { useCanEdit, useSpaceBySlug, useSpaceRecent } from './api'
import { SpaceSettingsDialog } from './settings-dialog'
import { ExportDialog } from '../importexport/export-dialog'
import { ImportDialog } from '../importexport/import-dialog'
import { useChildren, useCreatePage } from '../tree/api'
import { useToast } from '../../components/ui/toast'
import { requestSwitcherOpen } from '../search/switcher-request'

/**
 * SpacePage is the /s/:spaceSlug home (FE§3.2): the mark (or the space's
 * emoji), name and description; a "Find or start a page" field that opens
 * the quick switcher limited to this space, with a **+** that creates a root
 * page (hidden from readers); up to three recently edited pages as cards;
 * then the tree's top level in two columns with subpage counts.
 */
export function SpacePage() {
  const { spaceSlug } = useParams()
  const space = useSpaceBySlug(spaceSlug)
  const { setCrumbs } = useBreadcrumbs()
  const { data: me } = useMe()
  const [exporting, setExporting] = useState(false)
  const [importing, setImporting] = useState(false)

  useEffect(() => {
    setCrumbs(space ? [{ label: space.name }] : [])
    return () => setCrumbs([])
  }, [space, setCrumbs])

  if (!space) {
    return (
      <div className="p-6">
        <p className="text-sm text-text-muted">Space not found.</p>
        <Link to="/" className="text-sm text-accent">
          Back home
        </Link>
      </div>
    )
  }

  const canManage = space.myRole === 'OWNER' || me?.role === 'ADMIN'

  return (
    <div className="mx-auto flex max-w-[880px] flex-col items-center gap-8 px-6 py-8">
      <div className="flex w-full items-center justify-end gap-1">
        <button
          type="button"
          className="rounded-control px-2 py-1 text-sm text-text-muted hover:bg-bg-hover hover:text-text"
          data-testid="space-export-button"
          onClick={() => setExporting(true)}
        >
          Export
        </button>
        <button
          type="button"
          className="rounded-control px-2 py-1 text-sm text-text-muted hover:bg-bg-hover hover:text-text"
          data-testid="space-import-button"
          onClick={() => setImporting(true)}
        >
          Import
        </button>
        {canManage ? (
          <SpaceSettingsDialog
            spaceId={space.id}
            spaceName={space.name}
            spaceIcon={space.icon}
            spaceVisibility={space.visibility}
          />
        ) : null}
      </div>
      {exporting ? (
        <ExportDialog
          target={{ kind: 'space', spaceId: space.id }}
          onClose={() => setExporting(false)}
        />
      ) : null}
      {importing ? (
        <ImportDialog
          target={{ kind: 'space', spaceId: space.id }}
          onClose={() => setImporting(false)}
        />
      ) : null}

      <SpaceHero space={space} />
      <FindField spaceId={space.id} spaceName={space.name} />
      <RecentCards spaceId={space.id} />
      <RootPages spaceId={space.id} />
    </div>
  )
}

/** The centered mark, name and description (FE§3.2). */
function SpaceHero({ space }: { space: NonNullable<ReturnType<typeof useSpaceBySlug>> }) {
  return (
    <div className="flex flex-col items-center gap-2 text-center">
      {space.icon ? (
        <span className="text-5xl" aria-hidden>
          {space.icon}
        </span>
      ) : (
        <img src="/favicon.svg" alt="" className="h-14 w-14" />
      )}
      <h1 className="text-3xl font-bold" data-testid="space-title">
        {space.name}
      </h1>
      {space.description ? (
        <p className="max-w-[560px] text-sm text-text-muted">{space.description}</p>
      ) : null}
    </div>
  )
}

/**
 * The find field: clicking it opens the quick switcher limited to this space
 * (FE§3.2); the **+** creates a root page and is hidden from readers.
 */
function FindField({ spaceId, spaceName }: { spaceId: string; spaceName: string }) {
  const navigate = useNavigate()
  const createPage = useCreatePage()
  const { toast } = useToast()
  const { canEdit } = useCanEdit(spaceId)

  const createRootPage = () => {
    createPage.mutate(
      { spaceId, parentId: null, title: 'Untitled' },
      {
        onSuccess: (page) => navigate(`/p/${page.id}`),
        onError: () => toast('Could not create page'),
      },
    )
  }

  return (
    <div
      className="flex w-full max-w-[560px] items-center gap-2 rounded-full border border-border-strong bg-raised px-4 py-2 focus-within:ring-2 focus-within:ring-inset focus-within:ring-accent"
      data-testid="space-find-field"
    >
      <button
        type="button"
        className="flex-1 truncate text-left text-sm text-text-muted hover:text-text"
        onClick={() => requestSwitcherOpen(spaceId)}
      >
        Find or start a page in {spaceName}
      </button>
      {canEdit ? (
        <IconTip label="New page">
          <button
            type="button"
            aria-label="New page"
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-accent text-lg text-on-accent hover:opacity-90"
            data-testid="space-new-page-button"
            onClick={createRootPage}
          >
            +
          </button>
        </IconTip>
      ) : null}
    </div>
  )
}

/** Up to three recently edited pages as cards: title, excerpt, when. */
function RecentCards({ spaceId }: { spaceId: string }) {
  const { data: items } = useSpaceRecent(spaceId)
  if (!items || items.length === 0) return null
  return (
    <section
      className="grid w-full grid-cols-1 gap-3 sm:grid-cols-3"
      data-testid="space-recent"
      aria-label="Recent pages"
    >
      {items.slice(0, 3).map((item) => (
        <Link
          key={item.page.id}
          to={`/p/${item.page.id}`}
          className="flex flex-col gap-1.5 rounded-menu border border-border-strong bg-raised p-4 hover:bg-bg-hover"
        >
          <span className="flex items-center gap-1.5" data-testid="space-recent-title">
            <PageIcon icon={item.page.icon} isCollection={item.page.isCollection} />
            <span className="truncate text-sm font-semibold">{item.page.title || 'Untitled'}</span>
          </span>
          {item.excerpt ? (
            <span className="line-clamp-3 text-sm text-text-muted">{item.excerpt}</span>
          ) : null}
          <span className="mt-auto font-mono text-xs text-text-muted">
            {timeAgo(item.page.updatedAt)}
          </span>
        </Link>
      ))}
    </section>
  )
}

/** The tree's top level in two columns, each row with its subpage count. */
function RootPages({ spaceId }: { spaceId: string }) {
  const { data } = useChildren(spaceId)
  const { canEdit } = useCanEdit(spaceId)
  if (!data) return null
  return (
    <section className="flex w-full max-w-[680px] flex-col gap-2" data-testid="space-root-pages">
      <h2 className="text-sm font-semibold text-text-muted">Pages</h2>
      {data.length === 0 && (
        <p className="text-sm text-text-muted">
          No pages yet{canEdit ? '. Create one with the + above.' : '.'}
        </p>
      )}
      <ul className="grid grid-cols-1 gap-x-8 gap-y-1 md:grid-cols-2">
        {data.map((page) => (
          <li key={page.id} className="flex items-baseline gap-2">
            <Link
              to={`/p/${page.id}`}
              className="flex min-w-0 items-center gap-1.5 truncate text-base text-text hover:text-accent"
            >
              <PageIcon icon={page.icon} isCollection={page.isCollection} />
              <span className="truncate">{page.title || 'Untitled'}</span>
            </Link>
            {page.childCount && page.childCount > 0 ? (
              <span className="shrink-0 font-mono text-xs text-text-muted">
                {page.childCount} {page.childCount === 1 ? 'page' : 'pages'}
              </span>
            ) : null}
          </li>
        ))}
      </ul>
    </section>
  )
}

/** A short, plain "when": minutes, hours, days — no library (FE§3.2 cards). */
export function timeAgo(iso: string): string {
  const seconds = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000)
  const minutes = Math.floor(seconds / 60)
  if (minutes < 1) return 'just now'
  if (minutes < 60) return `${minutes} min ago`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return hours === 1 ? '1 hour ago' : `${hours} hours ago`
  const days = Math.floor(hours / 24)
  if (days < 7) return days === 1 ? 'yesterday' : `${days} days ago`
  return new Date(iso).toLocaleDateString()
}
