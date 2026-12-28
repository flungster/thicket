import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router'
import { useBreadcrumbs } from '../../components/layout/breadcrumbs'
import { useMe } from '../auth/api'
import { useSpaceBySlug } from './api'
import { useRecent } from '../pages/api'
import { SpaceSettingsDialog } from './settings-dialog'
import { ExportDialog } from '../importexport/export-dialog'
import { ImportDialog } from '../importexport/import-dialog'
import { useChildren } from '../tree/api'

/** SpacePage is the /s/:spaceSlug home: the root pages and recent ones. */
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

  const canManage = space?.myRole === 'OWNER' || me?.role === 'ADMIN'

  return (
    <div className="mx-auto flex max-w-[760px] flex-col gap-2 p-6">
      <div className="flex items-start justify-between gap-2">
        <h1 className="text-2xl font-semibold" data-testid="space-title">
          {space.icon ? `${space.icon} ` : ''}
          {space.name}
        </h1>
        <div className="flex items-center gap-1">
          {space ? (
            <button
              type="button"
              className="rounded-control px-2 py-1 text-sm text-text-muted hover:bg-bg-hover hover:text-text"
              data-testid="space-export-button"
              onClick={() => setExporting(true)}
            >
              Export
            </button>
          ) : null}
          {space ? (
            <button
              type="button"
              className="rounded-control px-2 py-1 text-sm text-text-muted hover:bg-bg-hover hover:text-text"
              data-testid="space-import-button"
              onClick={() => setImporting(true)}
            >
              Import
            </button>
          ) : null}
          {space && canManage ? (
            <SpaceSettingsDialog
              spaceId={space.id}
              spaceName={space.name}
              spaceIcon={space.icon}
              spaceVisibility={space.visibility}
            />
          ) : null}
        </div>
      </div>
      {space && exporting ? (
        <ExportDialog
          target={{ kind: 'space', spaceId: space.id }}
          onClose={() => setExporting(false)}
        />
      ) : null}
      {space && importing ? (
        <ImportDialog
          target={{ kind: 'space', spaceId: space.id }}
          onClose={() => setImporting(false)}
        />
      ) : null}
      {space.description ? <p className="text-sm text-text-muted">{space.description}</p> : null}
      <RootPages spaceId={space.id} />
      <RecentInSpace spaceId={space.id} />
    </div>
  )
}

function RootPages({ spaceId }: { spaceId: string }) {
  const { data } = useChildren(spaceId)
  if (!data) return null
  return (
    <section className="mt-4 flex flex-col gap-1" data-testid="space-root-pages">
      <h2 className="text-sm font-semibold text-text-muted">Pages</h2>
      {data.length === 0 && <p className="text-sm text-text-muted">No pages yet</p>}
      <PageLinks pages={data} />
    </section>
  )
}

function RecentInSpace({ spaceId }: { spaceId: string }) {
  // The API returns at most 20 recent pages across all spaces.
  const { pages } = useRecent(20)
  const recent = pages.filter((page) => page.spaceId === spaceId)
  if (recent.length === 0) return null
  return (
    <section className="mt-4 flex flex-col gap-1" data-testid="space-recent">
      <h2 className="text-sm font-semibold text-text-muted">Recent</h2>
      <PageLinks pages={recent} />
    </section>
  )
}

function PageLinks({ pages }: { pages: { id: string; title: string; icon?: string | null }[] }) {
  return (
    <ul className="flex flex-col gap-1">
      {pages.map((page) => (
        <li key={page.id}>
          <Link to={`/p/${page.id}`} className="text-base text-accent hover:underline">
            {page.icon ? `${page.icon} ` : ''}
            {page.title || 'Untitled'}
          </Link>
        </li>
      ))}
    </ul>
  )
}
