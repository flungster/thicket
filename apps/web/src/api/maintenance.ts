import { useSyncExternalStore } from 'react'

/**
 * The maintenance signal (specs/api.md §2.11 step 2, frontend.md "Backups,
 * maintenance and system pages"): any 503 MAINTENANCE from the API flips it,
 * and the maintenance screen takes over the page until the restore is over.
 * A tiny store beats threading state through every hook.
 */

let active = false
const listeners = new Set<() => void>()

/** Flip the signal on; called from the API error mapping. */
export function markMaintenance(): void {
  if (active) return
  active = true
  for (const listen of listeners) listen()
}

/** True once any API call answered 503 MAINTENANCE. */
export function isMaintenance(): boolean {
  return active
}

function subscribe(listen: () => void): () => void {
  listeners.add(listen)
  return () => listeners.delete(listen)
}

/** React binding of the signal. */
export function useMaintenance(): boolean {
  return useSyncExternalStore(subscribe, isMaintenance, isMaintenance)
}
