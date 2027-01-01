import { Navigate, Outlet, useLocation } from 'react-router'
import { ApiError } from '../../api/client'
import { Skeleton } from '../../components/ui/skeleton'
import { useMe } from './api'

/**
 * AuthGuard wraps the authenticated routes (specs/frontend.md §2): it
 * queries /me, redirects 401 to /login?next= and 503 SETUP_REQUIRED to
 * /setup. Children render only while the user is signed in.
 */
export function AuthGuard() {
  const { data, isPending, error } = useMe()
  const location = useLocation()

  if (error instanceof ApiError) {
    if (error.status === 401) {
      const next = encodeURIComponent(location.pathname + location.search)
      return <Navigate to={`/login?next=${next}`} replace />
    }
    if (error.status === 503 && error.code === 'SETUP_REQUIRED') {
      return <Navigate to="/setup" replace />
    }
  }

  if (isPending) {
    return (
      <div className="flex h-screen items-center justify-center">
        <Skeleton className="w-48" />
      </div>
    )
  }

  if (error || !data) {
    return (
      <div className="flex h-screen items-center justify-center px-4 text-sm text-text-muted">
        {error instanceof Error ? error.message : 'Something went wrong.'}
      </div>
    )
  }

  return <Outlet />
}
