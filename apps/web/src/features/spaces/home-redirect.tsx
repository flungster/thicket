import { Navigate } from 'react-router'
import { useSpaces } from './api'
import { useRecent } from '../pages/api'
import { CreateSpaceDialog } from './create-dialog'

/**
 * HomeRedirect sends "/" to the last visited page, else the first space home
 * (specs/frontend.md §2). With no spaces it offers the first one.
 */
export function HomeRedirect() {
  const { data, isLoading } = useSpaces()
  const recent = useRecent(1)
  if (isLoading || recent.isLoading) return null
  if (recent.pages[0]) return <Navigate to={`/p/${recent.pages[0].id}`} replace />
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
