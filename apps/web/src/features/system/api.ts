import { useEffect } from 'react'
import { api } from '../../api/client'

/**
 * The maintenance poll (specs/api.md §2.11 step 2): while the maintenance
 * signal is on, poll GET /maintenance and call `onDone` once the restore
 * committed and the endpoint answers `active: false`. A failed fetch means
 * the server is mid-swap; keep polling.
 */
export function useMaintenancePolling(active: boolean, onDone: () => void): void {
  useEffect(() => {
    if (!active) return
    let stopped = false
    const poll = async () => {
      try {
        const { data } = await api.GET('/maintenance')
        if (stopped) return
        if (data && !data.active) {
          onDone()
          return
        }
      } catch {
        // Server not answering yet: try again.
      }
      if (!stopped) window.setTimeout(poll, 2_000)
    }
    void poll()
    return () => {
      stopped = true
    }
  }, [active, onDone])
}
