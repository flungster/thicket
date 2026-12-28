import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import type { components } from '../../api/schema'
import { fetchPage, patchPageProperties, savePage, trackSave } from './api'
import { clearDraft, readDraft, writeDraft } from './draft'
import { setSaveStatus } from './save-status'

/** Debounce before the first autosave attempt (frontend.md §6). */
const AUTOSAVE_DEBOUNCE_MS = 1_000
/** Delay before retrying a save that failed for a non-conflict reason. */
const RETRY_DELAY_MS = 5_000
/** Base of a draft that recorded none: it never matches a stored version. */
const UNKNOWN_VERSION = 2_147_483_647

export interface PageDoc {
  title: string
  markdown: string
  version: number
  icon: string | null
  frontmatterRaw: string
}

type Page = components['schemas']['Page']
type Patch = { set: Record<string, unknown>; unset: string[] }

/** Refusals that sending again cannot fix, with what to tell the user. */
const REFUSALS: Record<number, string | null> = {
  400: null,
  401: 'Sign in again to save.',
  403: 'You can no longer edit this page.',
  404: 'This page no longer exists.',
  413: null,
}

/** Everything a save writes; equal signatures mean nothing to save. */
function signatureOf(s: PageDoc): string {
  return `${s.icon ?? ''}\n${s.title}\n${s.frontmatterRaw}\n${s.markdown}`
}

function draftOf(s: PageDoc) {
  return {
    version: s.version,
    title: s.title,
    frontmatterRaw: s.frontmatterRaw,
    contentMd: s.markdown,
  }
}

interface PageSaveOptions {
  /** Resolves once the page can be shown, before the first seed. */
  prepare: (page: Page, markdown: string) => Promise<void> | undefined
  /** The text was replaced from outside the editors: show `doc`. */
  onReplaced: (doc: PageDoc) => void
  onLinks: (links: Page['links']) => void
}

/**
 * The save controller of the page screen: seeds the document from the server
 * or a draft, autosaves it with If-Match through one promise chain, and
 * handles conflicts, retries and property patches.
 */
export function usePageSave(pageId: string, page: Page | undefined, options: PageSaveOptions) {
  const queryClient = useQueryClient()
  const [state, setState] = useState<PageDoc | null>(null)
  const [conflictOpen, setConflictOpen] = useState(false)
  // Why the server refused the last save, such as invalid front-matter.
  const [rejected, setRejected] = useState<string | null>(null)

  // Latest document for the debounced/serialized save chain.
  const stateRef = useRef<PageDoc | null>(null)
  const skipFirstChange = useRef(true)
  const handledSig = useRef<string | null>(null)
  // What the server holds, as far as this screen knows.
  const savedDoc = useRef<PageDoc | null>(null)
  const isSaved = (doc: PageDoc) =>
    savedDoc.current !== null && signatureOf(doc) === signatureOf(savedDoc.current)
  const debounce = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const saveChain = useRef<Promise<void>>(Promise.resolve())
  // A property edit refused by a conflict, for "Keep mine" to apply.
  const pendingPatch = useRef<Patch | null>(null)
  const retry = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const closed = useRef(false)
  const conflictOpenRef = useRef(conflictOpen)
  conflictOpenRef.current = conflictOpen
  const optionsRef = useRef(options)
  optionsRef.current = options

  /** The next link in the chain may run before React re-renders, so the ref
   * takes every new document right away. */
  const commit = (next: PageDoc | null) => {
    stateRef.current = next
    setState(next)
  }
  const edit = (patch: Partial<PageDoc>) => {
    if (stateRef.current) commit({ ...stateRef.current, ...patch })
  }

  // Seed from the server once, preferring a surviving draft. A restored
  // draft is unsaved work: the autosave effect must not skip its first
  // change, so the restored content gets pushed to the server.
  useEffect(() => {
    if (!page || state || !pageId) return
    let cancelled = false
    optionsRef.current.onLinks(page.links)
    let draft = readDraft(pageId)
    // A draft the server already holds has nothing left to save.
    if (
      draft &&
      draft.title === page.title &&
      draft.contentMd === page.contentMd &&
      (draft.frontmatterRaw ?? page.frontmatterRaw ?? '') === (page.frontmatterRaw ?? '')
    ) {
      clearDraft(pageId)
      draft = null
    }
    skipFirstChange.current = !draft
    handledSig.current = null
    const markdown = draft?.contentMd ?? page.contentMd
    const seed = () => {
      if (cancelled) return
      const seeded = {
        title: draft?.title ?? page.title,
        markdown,
        // A draft keeps its own base, so saving over newer text conflicts.
        version: draft ? (draft.version ?? UNKNOWN_VERSION) : page.version,
        icon: page.icon ?? null,
        frontmatterRaw: draft?.frontmatterRaw ?? page.frontmatterRaw ?? '',
      }
      savedDoc.current = draft ? null : seeded
      commit(seeded)
      optionsRef.current.onReplaced(seeded)
      if (draft && seeded.version !== page.version) {
        setConflictOpen(true)
        setSaveStatus('conflict')
      }
    }
    const ready = optionsRef.current.prepare(page, markdown)
    if (!ready) {
      seed()
      return
    }
    void ready.then(seed)
    return () => {
      cancelled = true
    }
  }, [page, state, pageId])

  // A rename from the tree, say, changes the page under an open screen. Take
  // it over when the text was left alone; anything else still conflicts.
  useEffect(() => {
    const base = savedDoc.current
    const current = stateRef.current
    if (!page || !base || !current || page.version <= current.version) return
    if (page.contentMd !== base.markdown) return
    if ((page.frontmatterRaw ?? '') !== base.frontmatterRaw) return
    const remote = {
      ...base,
      version: page.version,
      title: page.title,
      icon: page.icon ?? null,
    }
    const title = current.title === base.title ? remote.title : current.title
    const icon = current.icon === base.icon ? remote.icon : current.icon
    // Both sides changed the same field: leave it to the conflict dialog.
    if (title !== remote.title && remote.title !== base.title) return
    if (icon !== remote.icon && remote.icon !== base.icon) return
    savedDoc.current = remote
    edit({ version: remote.version, title, icon })
  }, [page])

  const markSaved = (sent: PageDoc, saved: Page) => {
    savedDoc.current = { ...sent, version: saved.version }
    edit({ version: saved.version })
    // Keeps the properties panel and tag chips current.
    queryClient.setQueryData(queryKeys.page(pageId), saved)
    // The save response carries the fresh outgoing links, so title-resolved
    // links update without a refetch.
    optionsRef.current.onLinks(saved.links)
    // Text typed during the request is still unsaved: keep its draft.
    const latest = stateRef.current
    if (latest && isSaved(latest)) clearDraft(pageId)
    else if (latest) writeDraft(pageId, draftOf(latest))
    setSaveStatus('saved')
    // Only the tree list this page's row lives in; invalidating the whole
    // `spaces` root refetches every space's tree on every autosave.
    queryClient.invalidateQueries({
      queryKey: queryKeys.treeChildren(saved.spaceId, saved.parentId ?? undefined),
    })
  }

  const put = (doc: PageDoc, version: number) => {
    const request = savePage(pageId, version, {
      title: doc.title,
      icon: doc.icon,
      frontmatterRaw: doc.frontmatterRaw,
      contentMd: doc.markdown,
    })
    trackSave(queryClient, pageId, request)
    return request
  }

  /** Shows why a write failed; a 409 opens the conflict dialog. */
  const report = (error: unknown) => {
    if (error instanceof ApiError && error.status === 409) {
      setSaveStatus('conflict')
      setConflictOpen(true)
      return
    }
    setSaveStatus('idle')
    setRejected(
      error instanceof ApiError
        ? (REFUSALS[error.status] ?? error.message)
        : 'Could not reach the server.',
    )
  }

  const runSave = (current: PageDoc): Promise<'saved' | 'conflict' | 'failed'> => {
    setSaveStatus('saving')
    // This save carries everything a pending retry would.
    clearTimeout(retry.current)
    return put(current, current.version)
      .then((saved) => {
        markSaved(current, saved)
        setRejected(null)
        return 'saved' as const
      })
      .catch((error: unknown) => {
        if (error instanceof ApiError && error.status === 409) {
          report(error)
          return 'conflict' as const
        }
        writeDraft(pageId, draftOf(current))
        // Wait for an edit; the draft keeps the text until then.
        if (error instanceof ApiError && error.status in REFUSALS) {
          report(error)
          return 'failed' as const
        }
        // Offline or server error: retry later.
        setSaveStatus('offline')
        clearTimeout(retry.current)
        if (!closed.current) retry.current = setTimeout(queueSave, RETRY_DELAY_MS)
        return 'failed' as const
      })
  }

  const queueSave = () => {
    saveChain.current = saveChain.current.then(async () => {
      const current = stateRef.current
      // An earlier link may have saved it already.
      if (current && !isSaved(current)) await runSave(current)
    })
  }

  /** Drafts unsaved edits, which the autosave effect may not have seen yet.
   * Returns false when there are none. */
  const keepDraft = () => {
    const current = stateRef.current
    if (!current || isSaved(current)) return false
    writeDraft(pageId, draftOf(current))
    return true
  }

  /** Saves unsaved edits now rather than after the debounce. */
  const flush = () => {
    if (!keepDraft() || conflictOpenRef.current) return
    // The autosave effect must not schedule the same content again.
    handledSig.current = signatureOf(stateRef.current as PageDoc)
    clearTimeout(debounce.current)
    queueSave()
  }
  const latest = () => stateRef.current

  // Sends a property patch over `current` and takes over the front-matter
  // the server answers with. The signature guard is updated so the autosave
  // effect does not immediately PUT the same content back.
  const sendPatch = async (current: PageDoc, patch: Patch) => {
    const updated = await patchPageProperties(pageId, current.version, patch)
    const frontmatterRaw = updated.frontmatterRaw ?? ''
    savedDoc.current = { ...current, version: updated.version, frontmatterRaw }
    handledSig.current = signatureOf(savedDoc.current)
    const latest = stateRef.current
    // Front-matter typed while the request was in flight stays on screen
    // and is saved next.
    const typed = latest !== null && latest.frontmatterRaw !== current.frontmatterRaw
    edit({
      version: updated.version,
      frontmatterRaw: typed ? latest.frontmatterRaw : frontmatterRaw,
    })
    if (latest && !typed) optionsRef.current.onReplaced({ ...latest, frontmatterRaw })
    // Keeps the properties panel and tag chips current.
    queryClient.setQueryData(queryKeys.page(pageId), updated)
    setRejected(null)
    setSaveStatus('saved')
    // Narrow like markSaved: this page's tree list only, not every space.
    queryClient.invalidateQueries({
      queryKey: queryKeys.treeChildren(updated.spaceId, updated.parentId ?? undefined),
    })
  }

  // Properties panel edits (M3-T03b): PATCH /pages/{id}/properties through
  // the same save chain as autosave, so the version If-Match carries is the
  // freshest one.
  const patchProperties = (set: Patch['set'], unset: string[]) => {
    saveChain.current = saveChain.current.then(async () => {
      let current = stateRef.current
      if (!current) return
      const patch = { set, unset }
      // Save pending edits first: the patch response replaces the
      // front-matter and would otherwise overwrite unsaved source edits.
      if (!isSaved(current)) {
        clearTimeout(debounce.current)
        const result = await runSave(current)
        // "Keep mine" applies the patch after the text.
        if (result === 'conflict') pendingPatch.current = patch
        if (result !== 'saved') return
        current = stateRef.current
        if (!current) return
      }
      try {
        await sendPatch(current, patch)
      } catch (error) {
        if (error instanceof ApiError && error.status === 409) pendingPatch.current = patch
        report(error)
      }
    })
  }

  // Autosave: mirror to the draft immediately, save after the debounce.
  // Version bumps from a completed save must not re-trigger the effect,
  // hence the content signature guard.
  useEffect(() => {
    if (!state || !pageId) return
    const signature = signatureOf(state)
    if (signature === handledSig.current) return
    handledSig.current = signature
    if (skipFirstChange.current) {
      skipFirstChange.current = false
      return
    }
    writeDraft(pageId, draftOf(state))
    if (conflictOpen) return
    clearTimeout(debounce.current)
    debounce.current = setTimeout(queueSave, AUTOSAVE_DEBOUNCE_MS)
  }, [state, pageId, conflictOpen])

  // Not the autosave effect's cleanup: that runs on every state change, such
  // as a version bump, and would drop a pending save.
  useEffect(() => () => clearTimeout(debounce.current), [pageId, conflictOpen])

  // A closed page stops retrying; its draft is saved on the next visit.
  useEffect(() => {
    closed.current = false
    return () => {
      closed.current = true
      clearTimeout(retry.current)
    }
  }, [])

  // Drops local text and reseeds from a fresh fetch, after a restore or
  // "Reload theirs".
  const reload = () => {
    clearTimeout(debounce.current)
    clearTimeout(retry.current)
    pendingPatch.current = null
    clearDraft(pageId)
    setRejected(null)
    setConflictOpen(false)
    queryClient.removeQueries({ queryKey: queryKeys.page(pageId) })
    commit(null)
    skipFirstChange.current = true
    setSaveStatus('saved')
  }

  const keepMine = () => {
    const current = stateRef.current
    if (!current) return
    setConflictOpen(false)
    setRejected(null)
    saveChain.current = saveChain.current.then(async () => {
      // Re-save over the new version: fetch it, then write with its version.
      // The response carries the fresh version; keeping that (not the
      // pre-fetch) stops the next autosave from conflicting again.
      try {
        const latest = await fetchPage(pageId)
        const patch = pendingPatch.current
        // A refused property edit over saved text must not send that text.
        if (!patch || !isSaved(current)) {
          markSaved(current, await put(current, latest.version))
        }
        if (patch) {
          // A PUT above moved the document on; without one, patch over theirs.
          const now = stateRef.current?.version
          const version = now && now !== current.version ? now : latest.version
          await sendPatch({ ...current, version }, patch)
          reload()
        }
      } catch (error) {
        report(error)
        // The text is still unsaved: offer the choices again.
        setConflictOpen(true)
      }
    })
  }

  return {
    state,
    edit,
    flush,
    keepDraft,
    latest,
    patchProperties,
    reload,
    keepMine,
    conflictOpen,
    setConflictOpen,
    rejected,
  }
}
