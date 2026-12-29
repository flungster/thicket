import { useCallback } from 'react'
import { useMaintenance } from '../../api/maintenance'
import { useMaintenancePolling } from './api'

/**
 * The maintenance screen (specs/frontend.md, API§2.11 step 2): when any API
 * call answered 503 MAINTENANCE it replaces the whole page with "Restoring
 * a backup", polls GET /api/v1/maintenance, and reloads the app once the
 * restore committed and the server answers again.
 */
export function MaintenanceScreen() {
  const active = useMaintenance()
  const onDone = useCallback(() => window.location.reload(), [])
  useMaintenancePolling(active, onDone)

  if (!active) return null
  return (
    <div
      className="fixed inset-0 z-50 flex flex-col items-center justify-center gap-2 bg-bg"
      data-testid="maintenance-screen"
      role="alert"
    >
      <p className="text-lg font-semibold text-text">Restoring a backup</p>
      <p className="text-sm text-text-muted">
        The instance is restoring a backup. This page refreshes itself when the restore is done.
      </p>
    </div>
  )
}
