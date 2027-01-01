import { useSyncExternalStore } from 'react'

/**
 * "Show the properties panel with an empty row" signal from the TopBar menu's
 * Add property to the page screen (V1.2-T11, specs/polish.md story 32). A
 * pending flag rather than a counter: the request must survive the panel
 * mounting late (the screen waits for the role query), and a request must not
 * reopen the panel when navigating to another page — so the panel consumes it
 * once it has opened. No context plumbing crosses the layout boundary.
 */
let pending = false
const listeners = new Set<() => void>()

function notify() {
  for (const listener of listeners) listener()
}

export function requestPropertiesAdd() {
  pending = true
  notify()
}

/** Clears the flag; returns true when a request was waiting. */
export function takePropertiesRequest(): boolean {
  if (!pending) return false
  pending = false
  notify()
  return true
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** React binding: whether an add-property request is waiting. */
export function usePropertiesRequest(): boolean {
  return useSyncExternalStore(subscribe, () => pending)
}
