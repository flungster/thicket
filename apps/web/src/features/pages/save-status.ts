import { useSyncExternalStore } from 'react'

/**
 * Autosave status for the TopBar indicator (specs/frontend.md §6):
 * "Saving…", "Saved", "Offline — retrying", "Conflict".
 *
 * A tiny module store: the page screen writes, the TopBar reads, and no
 * React context plumbing crosses the layout boundary.
 */
export type SaveStatus = 'idle' | 'saving' | 'saved' | 'offline' | 'conflict'

let status: SaveStatus = 'idle'
const listeners = new Set<() => void>()

export function setSaveStatus(next: SaveStatus) {
  if (next === status) return
  status = next
  for (const listener of listeners) listener()
}

export function getSaveStatus(): SaveStatus {
  return status
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

/** React binding for the save status. */
export function useSaveStatus(): SaveStatus {
  return useSyncExternalStore(subscribe, getSaveStatus)
}
