/**
 * localStorage drafts for the page screen (specs/frontend.md §6): the last
 * unsaved title/front-matter/content stay under `thicket:draft:<pageId>` until a save
 * succeeds, so a forced offline save failure does not lose typed text.
 */
export interface PageDraft {
  /** The page version the edits were made on. Absent in older drafts. */
  version?: number
  title: string
  /** Absent in drafts written before it was kept. */
  frontmatterRaw?: string
  contentMd: string
  savedAt: number
}

function draftKey(pageId: string) {
  return `thicket:draft:${pageId}`
}

/** Whose drafts the browser holds. */
const OWNER_KEY = 'thicket:draft-owner'
// Set on sign-out, so a screen still closing cannot put its text back.
let signedOut = false

/** Removes every draft. */
export function clearDrafts() {
  signedOut = true
  try {
    for (const key of Object.keys(localStorage)) {
      if (key.startsWith(draftKey(''))) localStorage.removeItem(key)
    }
  } catch {
    // Ignore.
  }
}

/** Called on sign-in; drafts left by someone else are removed. */
export function claimDrafts(userId: string) {
  try {
    const owner = localStorage.getItem(OWNER_KEY)
    if (owner !== null && owner !== userId) clearDrafts()
    localStorage.setItem(OWNER_KEY, userId)
  } catch {
    // Ignore.
  }
  signedOut = false
}

export function writeDraft(pageId: string, draft: Omit<PageDraft, 'savedAt'>) {
  if (signedOut) return
  try {
    localStorage.setItem(
      draftKey(pageId),
      JSON.stringify({ ...draft, savedAt: Date.now() } satisfies PageDraft),
    )
  } catch {
    // Storage full or blocked: drafts are best-effort.
  }
}

export function readDraft(pageId: string): PageDraft | null {
  try {
    const raw = localStorage.getItem(draftKey(pageId))
    return raw ? (JSON.parse(raw) as PageDraft) : null
  } catch {
    return null
  }
}

export function clearDraft(pageId: string) {
  try {
    localStorage.removeItem(draftKey(pageId))
  } catch {
    // Ignore.
  }
}
