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

export function writeDraft(pageId: string, draft: Omit<PageDraft, 'savedAt'>) {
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
