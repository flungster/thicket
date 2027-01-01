import { useSyncExternalStore } from 'react'

/**
 * "Open the quick switcher" signal from the sidebar's Search row (FE§3.1) to
 * the switcher itself, a tiny module store like the history request: the
 * sidebar writes, the switcher reads, and no context plumbing crosses the
 * layout boundary. The counter lets the switcher react to each request
 * without caring about its value.
 */
let request = 0
const listeners = new Set<() => void>()

export function requestSwitcherOpen() {
  request += 1
  for (const listener of listeners) listener()
}

export function getSwitcherRequest(): number {
  return request
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** React binding: the number of switcher-open requests so far. */
export function useSwitcherRequest(): number {
  return useSyncExternalStore(subscribe, getSwitcherRequest)
}
