import { useEffect } from 'react'
import { Link, useParams } from 'react-router'
import { useBreadcrumbs } from '../../components/layout/breadcrumbs'
import { useSpaceBySlug } from './api'

/** SpacePage is the /s/:spaceSlug home: space name and an entry into its tree. */
export function SpacePage() {
  const { spaceSlug } = useParams()
  const space = useSpaceBySlug(spaceSlug)
  const { setCrumbs } = useBreadcrumbs()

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

  return (
    <div className="mx-auto flex max-w-[760px] flex-col gap-2 p-6">
      <h1 className="text-2xl font-semibold" data-testid="space-title">
        {space.icon ? `${space.icon} ` : ''}
        {space.name}
      </h1>
      {space.description ? <p className="text-sm text-text-muted">{space.description}</p> : null}
      <p className="text-sm text-text-muted">
        Pick a page in the sidebar. Add pages with the + that appears on a row.
      </p>
    </div>
  )
}
