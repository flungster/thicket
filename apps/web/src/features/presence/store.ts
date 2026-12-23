/**
 * Whether the local user is typing (M3-T08b): the editor writes, the presence
 * heartbeat reads. UI-only state; nothing renders from it.
 */

/** A change counts as "editing" this long; longer than the 20 s beat, so none is missed. */
export const EDITING_WINDOW_MS = 25_000

let editedPageId: string | undefined
let editingUntil = 0

/** notePresenceEdit marks the local user as actively typing on a page. */
export function notePresenceEdit(pageId: string | undefined) {
  editedPageId = pageId
  editingUntil = Date.now() + EDITING_WINDOW_MS
}

/** isPresenceEditing is the heartbeat's editing flag. */
export function isPresenceEditing(pageId: string): boolean {
  return pageId === editedPageId && Date.now() < editingUntil
}
