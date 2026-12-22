import { useSyncExternalStore } from 'react'

/**
 * Presence module store (M3-T08b): the page screen writes the heartbeat and
 * the editors list, the TopBar reads it, and no React context crosses the
 * layout boundary — the same pattern as save-status. Presence is advisory
 * (Q-014 decision 7): every failure path leaves the last list in place.
 */

export interface PresenceEditor {
  id: string
  displayName: string
}

/** A change counts as "editing" for this long. */
export const EDITING_WINDOW_MS = 15_000

let editors: PresenceEditor[] = []
let editingUntil = 0
const listeners = new Set<() => void>()

function emit() {
  for (const listener of listeners) listener()
}

/** setPresenceEditors replaces the active-editors list from a heartbeat. */
export function setPresenceEditors(next: PresenceEditor[]) {
  const same =
    next.length === editors.length &&
    next.every((e, i) => e.id === editors[i].id && e.displayName === editors[i].displayName)
  if (same) return
  editors = next
  emit()
}

/** getPresenceEditors is the snapshot for the TopBar indicator. */
export function getPresenceEditors(): PresenceEditor[] {
  return editors
}

/** clearPresence empties the list (page left or heartbeat stopped). */
export function clearPresence() {
  if (editors.length === 0) return
  editors = []
  emit()
}

/** notePresenceEdit marks the local user as actively typing. */
export function notePresenceEdit() {
  editingUntil = Date.now() + EDITING_WINDOW_MS
}

/** isPresenceEditing is the heartbeat's editing flag. */
export function isPresenceEditing(): boolean {
  return Date.now() < editingUntil
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

/** React binding for the active-editors list. */
export function usePresenceEditors(): PresenceEditor[] {
  return useSyncExternalStore(subscribe, getPresenceEditors)
}
