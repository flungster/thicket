import { useSyncExternalStore } from 'react'

/**
 * "Open the quick switcher" signal from the sidebar's Search row (FE§3.1) or
 * a space home's find field (FE§3.2) to the switcher itself, a tiny module
 * store like the history request: the caller writes, the switcher reads, and
 * no context plumbing crosses the layout boundary. The counter lets the
 * switcher react to each request without caring about its value. The scope
 * carries an optional space the switcher limits itself to (FE§3.2); a request
 * without a scope opens it across every space.
 */
let request = 0
let scope: string | undefined
const listeners = new Set<() => void>()

export function requestSwitcherOpen(spaceId?: string) {
  request += 1
  scope = spaceId
  for (const listener of listeners) listener()
}

export function getSwitcherRequest(): number {
  return request
}

export function getSwitcherScope(): string | undefined {
  return scope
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

/** React binding: the space the latest open request was scoped to, if any. */
export function useSwitcherScope(): string | undefined {
  return useSyncExternalStore(subscribe, getSwitcherScope)
}
