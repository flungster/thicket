import { Link } from 'react-router'
import type { components } from '../../api/schema'
import { PageIcon } from '../../components/page-icon'
import { useChildren } from '../tree/api'

type Page = components['schemas']['Page']

/**
 * SubpagesSection lists a page's children under the body, for collection rows
 * and the pages below them only: the sidebar does not show those (FE§3).
 */
export function SubpagesSection({ page }: { page: Page }) {
  const belowCollection = page.breadcrumbs?.some((crumb) => crumb.isCollection) ?? false
  const { data: children } = useChildren(page.spaceId, page.id, belowCollection)
  if (!belowCollection || !children || children.length === 0) return null

  return (
    <section className="flex flex-col gap-1" data-testid="subpages-section">
      <h2 className="text-sm font-semibold text-text-muted">Subpages</h2>
      <ul className="flex flex-col">
        {children.map((child) => (
          <li key={child.id}>
            <Link
              to={`/p/${child.id}`}
              className="flex items-center gap-1.5 truncate rounded-control px-1 py-0.5 text-sm text-text hover:bg-bg-hover"
            >
              <PageIcon icon={child.icon} isCollection={child.isCollection} />
              <span className="truncate">{child.title || 'Untitled'}</span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}
