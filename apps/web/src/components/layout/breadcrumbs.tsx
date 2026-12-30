import { ChevronRight } from 'lucide-react'
import { createContext, useContext, useMemo, useState, type ReactNode } from 'react'
import { Link } from 'react-router'

/** One breadcrumb crumb; `to` makes it a link. */
export interface Crumb {
  label: string
  to?: string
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

/** BreadcrumbTrail renders the crumbs; the app name is the implicit root. */
export function BreadcrumbTrail() {
  const { crumbs } = useBreadcrumbs()
  return (
    <nav
      className="flex items-center gap-1 text-sm text-text-muted"
      data-testid="breadcrumb"
      aria-label="Breadcrumb"
    >
      <Link to="/" className="hover:text-text">
        Thicket
      </Link>
      {crumbs.map((crumb, index) => (
        <span key={index} className="flex items-center gap-1">
          <ChevronRight className="h-3.5 w-3.5" aria-hidden />
          {crumb.to ? (
            <Link to={crumb.to} className="hover:text-text">
              {crumb.label}
            </Link>
          ) : (
            <span className="text-text">{crumb.label}</span>
          )}
        </span>
      ))}
    </nav>
  )
}
