import { Navigate } from 'react-router'
import { useSpaces } from './api'
import { CreateSpaceDialog } from './create-dialog'

/**
 * HomeRedirect sends "/" to the first space (specs/frontend.md §2: the
 * last-visited page arrives with the page screen). With no spaces it offers
 * the first one.
 */
export function HomeRedirect() {
  const { data, isLoading } = useSpaces()
  if (isLoading) return null
  if (data && data.length > 0) {
    return <Navigate to={`/s/${data[0].slug}`} replace />
  }
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-3 p-6 text-center">
      <p className="text-text-muted">No spaces yet. Create your first one.</p>
      <CreateSpaceDialog triggerLabel="Create space" testId="first-space" />
    </div>
  )
}
