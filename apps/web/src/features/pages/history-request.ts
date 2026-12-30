import { useSyncExternalStore } from 'react'

/**
 * "Open the history drawer" signal from the TopBar menu to the page screen
 * (FE§8.3: the TopBar ⋯ has History). A tiny module store, like the save
 * status: the menu writes, the page screen reads, and no context plumbing
 * crosses the layout boundary. The counter lets the screen react to each
 * request without caring about its value.
 */
let request = 0
const listeners = new Set<() => void>()

export function requestHistoryOpen() {
  request += 1
  for (const listener of listeners) listener()
}

export function getHistoryRequest(): number {
  return request
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** React binding: the number of history-open requests so far. */
export function useHistoryRequest(): number {
  return useSyncExternalStore(subscribe, getHistoryRequest)
}
