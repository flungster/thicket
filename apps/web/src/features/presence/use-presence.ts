import { useEffect } from 'react'
import { api, unwrap } from '../../api/client'
import { clearPresence, isPresenceEditing, setPresenceEditors, type PresenceEditor } from './store'

/** Heartbeat interval (plan M3-T08): every 20 s while the page is open. */
export const HEARTBEAT_MS = 20_000

/**
 * usePresence heartbeats POST /pages/{pageId}/presence every 20 s while the
 * page is open and keeps the module store's editors list current. Editing is
 * advisory: failures are swallowed and the banner simply stays as it was.
 */
export function usePresence(pageId: string | undefined) {
  useEffect(() => {
    if (!pageId) {
      clearPresence()
      return
    }
    let cancelled = false
    const beat = async () => {
      try {
        const res = await unwrap<{ editors: PresenceEditor[] }>(
          api.POST('/pages/{pageId}/presence', {
            params: { path: { pageId } },
            body: { editing: isPresenceEditing() },
          }),
        )
        if (!cancelled) setPresenceEditors(res.editors)
      } catch {
        // Advisory only; the next heartbeat tries again.
      }
    }
    void beat()
    const timer = setInterval(() => void beat(), HEARTBEAT_MS)
    return () => {
      cancelled = true
      clearInterval(timer)
      clearPresence()
    }
  }, [pageId])
}
