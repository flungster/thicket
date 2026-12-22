/**
 * Whether the local user is typing (M3-T08b): the editor writes, the presence
 * heartbeat reads. UI-only state; nothing renders from it.
 */

/** A change counts as "editing" for this long. */
export const EDITING_WINDOW_MS = 15_000

let editingUntil = 0

/** notePresenceEdit marks the local user as actively typing. */
export function notePresenceEdit() {
  editingUntil = Date.now() + EDITING_WINDOW_MS
}

/** isPresenceEditing is the heartbeat's editing flag. */
export function isPresenceEditing(): boolean {
  return Date.now() < editingUntil
}
