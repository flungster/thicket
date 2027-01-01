import { ChevronRight } from 'lucide-react'
import { createContext, useContext, useMemo, useState, type ReactNode } from 'react'
import { Link } from 'react-router'
import { PageIcon } from '../page-icon'

/** One breadcrumb crumb; `to` makes it a link. */
export interface Crumb {
  label: string
  to?: string
  icon?: string | null
  isCollection?: boolean
}

interface BreadcrumbsApi {
  crumbs: Crumb[]
  setCrumbs: (crumbs: Crumb[]) => void
}

const BreadcrumbsContext = createContext<BreadcrumbsApi>({
  crumbs: [],
  setCrumbs: () => {},
})

/** BreadcrumbsProvider hosts the crumb state; screens set it via useBreadcrumbs. */
export function BreadcrumbsProvider({ children }: { children: ReactNode }) {
  const [crumbs, setCrumbs] = useState<Crumb[]>([])
  // Stable identity between crumb changes: a fresh value object on every
  // render re-renders every consumer and re-runs their effects, which on a
  // mounted tree turns each commit into more scheduled work.
  const value = useMemo(() => ({ crumbs, setCrumbs }), [crumbs])
  return <BreadcrumbsContext.Provider value={value}>{children}</BreadcrumbsContext.Provider>
}

/** useBreadcrumbs lets a screen publish its crumbs to the TopBar. */
export function useBreadcrumbs() {
  return useContext(BreadcrumbsContext)
}

/** BreadcrumbTrail renders the crumbs; the app name is the implicit root. It
 * takes the room the TopBar's other controls leave and cuts long names short,
 * so they stay on screen on a phone (R9-F37). */
export function BreadcrumbTrail() {
  const { crumbs } = useBreadcrumbs()
  return (
    <nav
      className="flex min-w-0 flex-1 items-center gap-1 overflow-hidden py-1 text-sm text-text-muted"
      data-testid="breadcrumb"
      aria-label="Breadcrumb"
    >
      <Link to="/" className="shrink-0 hover:text-text">
        Thicket
      </Link>
      {crumbs.map((crumb, index) => (
        <span key={index} className="flex min-w-0 items-center gap-1">
          <ChevronRight className="h-3.5 w-3.5 shrink-0" aria-hidden />
          {crumb.to ? (
            <Link
              to={crumb.to}
              className="flex min-w-0 items-center gap-1 truncate hover:text-text"
            >
              <PageIcon icon={crumb.icon} isCollection={crumb.isCollection} />
              <span className="truncate">{crumb.label}</span>
            </Link>
          ) : (
            <span className="flex min-w-0 items-center gap-1 truncate text-text">
              <PageIcon icon={crumb.icon} isCollection={crumb.isCollection} />
              <span className="truncate">{crumb.label}</span>
            </span>
          )}
        </span>
      ))}
    </nav>
  )
}
