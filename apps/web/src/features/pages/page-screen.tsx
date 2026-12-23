import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { ApiError, api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import type { components } from '../../api/schema'
import { MilkdownEditor } from '@thicket/editor'
import { Link, useParams, useNavigate } from 'react-router'
import { savePage, uploadFile, usePage } from './api'
import { BacklinksSection } from './backlinks'
import { clearDraft, readDraft, writeDraft } from './draft'
import { setSaveStatus } from './save-status'
import { EmojiPicker } from './emoji-picker'
import { PropertiesPanel } from './properties-panel'
import { SourceMode } from './source-mode'
import { joinFile, splitFile } from './source-split'
import { DiffView } from '../history/diff-view'
import { HistoryDrawer } from '../history/history-drawer'
import { pageTags } from '../tags/tags'
import { usePresence } from '../presence/api'
import { notePresenceEdit } from '../presence/store'

/** Debounce before the first autosave attempt (frontend.md §6). */
const AUTOSAVE_DEBOUNCE_MS = 1_000
/** Delay before retrying a save that failed for a non-conflict reason. */
const RETRY_DELAY_MS = 5_000
/** Base of a draft that recorded none: it never matches a stored version. */
const UNKNOWN_VERSION = 2_147_483_647

interface ScreenState {
  title: string
  markdown: string
  version: number
  icon: string | null
  frontmatterRaw: string
}

/** Resolved `[[Title|uuid]]` targets in the content (markdown.md §3.1). */
const WIKI_ID_RE =
  /\[\[[^[\]\n|]*\|([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\]\]/g

/** Everything a save writes; equal signatures mean nothing to save. */
function signatureOf(s: ScreenState): string {
  return `${s.icon ?? ''}\n${s.title}\n${s.frontmatterRaw}\n${s.markdown}`
}

function draftOf(s: ScreenState) {
  return {
    version: s.version,
    title: s.title,
    frontmatterRaw: s.frontmatterRaw,
    contentMd: s.markdown,
  }
}

function wikiLinkIds(markdown: string): string[] {
  WIKI_ID_RE.lastIndex = 0
  return Array.from(new Set(Array.from(markdown.matchAll(WIKI_ID_RE), (m) => m[1])))
}

/**
 * The page screen (M1-T11b): title field, icon slot, editor and autosave.
 * Saves are serialized through a promise chain and carry If-Match; a 409
 * opens the conflict dialog, network failures keep a localStorage draft and
 * retry. Unsaved edits are mirrored to the draft on every change.
 *
 * Wiki links (M2-T08b): resolved `[[Title|uuid]]` targets are hydrated
 * before the editor mounts, because the editor's resolveLink prop is
 * synchronous; the [[ popup searches via GET /pages/suggest and its
 * "Create page" option POSTs a sibling page.
 */
export function PageScreen() {
  const { pageId } = useParams<{ pageId: string }>()
  // Keyed: no editor state may carry over from one page to the next.
  return <PageView key={pageId} />
}

function PageView() {
  const { pageId } = useParams<{ pageId: string }>()
  // Presence heartbeat (M3-T08b): 20 s beats while the page is open; the
  // TopBar indicator reads the same query.
  const typing = usePresence(pageId).filter((other) => other.editing)
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { data: page, isLoading, isError } = usePage(pageId ?? '')

  const [state, setState] = useState<ScreenState | null>(null)
  const [conflictOpen, setConflictOpen] = useState(false)
  // Why the server refused the last save, such as invalid front-matter.
  const [rejected, setRejected] = useState<string | null>(null)
  const [iconPickerOpen, setIconPickerOpen] = useState(false)
  const [reloadKey, setReloadKey] = useState(0)
  // Raw source mode (M3-T02b, frontend.md §5): ⌘/Ctrl / toggles a
  // CodeMirror view of the full file. Edits split back into frontmatterRaw
  // and markdown on every keystroke, so the shared autosave/conflict chain
  // saves them like any editor change; leaving the mode remounts the editor.
  const [sourceMode, setSourceMode] = useState(false)
  const [sourceText, setSourceText] = useState('')
  const sourceModeRef = useRef(sourceMode)
  sourceModeRef.current = sourceMode
  // History drawer (⌘⇧H) and the conflict dialog's Compare view.
  const [historyOpen, setHistoryOpen] = useState(false)
  const [compareOpen, setCompareOpen] = useState(false)
  const [theirsContent, setTheirsContent] = useState<string | null>(null)

  // Latest state for the debounced/serialized save chain.
  const stateRef = useRef<ScreenState | null>(null)
  stateRef.current = state
  const skipFirstChange = useRef(true)
  const handledSig = useRef<string | null>(null)
  const savedSig = useRef<string | null>(null)
  const debounce = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const saveChain = useRef<Promise<void>>(Promise.resolve())
  // Wiki-link resolution for the editor's synchronous resolveLink prop.
  const resolveMap = useRef(new Map<string, { title: string; exists: boolean }>())
  // Unresolved-form [[Title]] resolution via the page's links:
  // lowercased title → target, refreshed from every save response.
  const linksMap = useRef(new Map<string, { pageId: string; title: string }>())

  const applyLinks = (links: { title: string; pageId: string | null }[] | undefined) => {
    linksMap.current = new Map()
    for (const link of links ?? []) {
      if (link.pageId) {
        linksMap.current.set(link.title.toLowerCase(), { pageId: link.pageId, title: link.title })
      }
    }
  }

  // Seed from the server once, preferring a surviving draft. A restored
  // draft is unsaved work: the autosave effect must not skip its first
  // change, so the restored content gets pushed to the server. Wiki-link
  // targets are fetched first so links render resolved on the first paint.
  useEffect(() => {
    if (!page || state || !pageId) return
    let cancelled = false
    applyLinks(page.links)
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
      savedSig.current = draft ? null : signatureOf(seeded)
      setState(seeded)
      if (draft && seeded.version !== page.version) {
        setConflictOpen(true)
        setSaveStatus('conflict')
      }
    }
    const missing = wikiLinkIds(markdown).filter((id) => !resolveMap.current.has(id))
    if (missing.length === 0) {
      seed()
      return
    }
    void Promise.allSettled(
      missing.map((id) =>
        unwrap(api.GET('/pages/{pageId}', { params: { path: { pageId: id } } }))
          .then((target) => [id, { title: target.title, exists: true }] as const)
          .catch(() => [id, { title: '', exists: false }] as const),
      ),
    ).then((results) => {
      for (const result of results) {
        if (result.status === 'fulfilled') {
          const [id, entry] = result.value
          resolveMap.current.set(id, entry)
        }
      }
      seed()
    })
    return () => {
      cancelled = true
    }
  }, [page, state, pageId])

  // The next link in the save chain may run before React re-renders, so the
  // ref takes the new version right away.
  const markSaved = (sent: ScreenState, version: number) => {
    savedSig.current = signatureOf(sent)
    if (stateRef.current) stateRef.current = { ...stateRef.current, version }
    setState((prev) => (prev ? { ...prev, version } : prev))
  }

  /** Resolves true when the server holds `current`. */
  const runSave = (current: ScreenState | null): Promise<boolean> => {
    if (!current || !pageId) return Promise.resolve(false)
    setSaveStatus('saving')
    return savePage(pageId, current.version, {
      title: current.title,
      icon: current.icon,
      frontmatterRaw: current.frontmatterRaw,
      contentMd: current.markdown,
    })
      .then((updated) => {
        markSaved(current, updated.version)
        setRejected(null)
        // Keeps the properties panel and tag chips current.
        queryClient.setQueryData(queryKeys.page(pageId), updated)
        // The save response carries the fresh outgoing links, so
        // title-resolved links update without a refetch.
        applyLinks(updated.links)
        // Text typed during the request is still unsaved: keep its draft.
        const latest = stateRef.current
        if (latest && signatureOf(latest) === savedSig.current) clearDraft(pageId)
        else if (latest) writeDraft(pageId, draftOf(latest))
        setSaveStatus('saved')
        queryClient.invalidateQueries({ queryKey: queryKeys.spaces })
        return true
      })
      .catch((error: unknown) => {
        if (error instanceof ApiError && error.status === 409) {
          setSaveStatus('conflict')
          setConflictOpen(true)
          return false
        }
        writeDraft(pageId, draftOf(current))
        // Sending the same content again cannot succeed: wait for an edit.
        if (error instanceof ApiError && (error.status === 400 || error.status === 413)) {
          setSaveStatus('idle')
          setRejected(error.message)
          return false
        }
        // Offline or server error: retry later.
        setSaveStatus('offline')
        setTimeout(() => {
          queueSave()
        }, RETRY_DELAY_MS)
        return false
      })
  }

  const queueSave = () => {
    saveChain.current = saveChain.current.then(async () => {
      await runSave(stateRef.current)
    })
  }

  // Source-mode toggle (⌘/Ctrl /, frontend.md §5). Entering seeds the
  // CodeMirror text from the stored front-matter and body; leaving relies on
  // handleSourceChange having kept state in sync, remounts the editor and
  // saves at once so the page reloads with the edited properties.
  const toggleSourceMode = () => {
    if (!state) return
    if (!sourceMode) {
      setSourceText(joinFile(state.frontmatterRaw, state.markdown))
      setSourceMode(true)
      return
    }
    setSourceMode(false)
    setReloadKey((key) => key + 1)
    if (signatureOf(state) !== savedSig.current && !conflictOpen) {
      clearTimeout(debounce.current)
      queueSave()
    }
  }
  const toggleSourceModeRef = useRef(toggleSourceMode)
  toggleSourceModeRef.current = toggleSourceMode

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || event.altKey) return
      if (event.key === '/') {
        event.preventDefault()
        event.stopPropagation()
        toggleSourceModeRef.current()
        return
      }
      // ⌘/Ctrl ⇧ H: page history (frontend.md §5).
      if (event.shiftKey && (event.key === 'H' || event.key === 'h')) {
        event.preventDefault()
        event.stopPropagation()
        setHistoryOpen((open) => !open)
      }
    }
    // Capture: the toggle wins over whatever the focused editor does with ⌘/.
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [])

  // Keep the screen state in sync while typing in source mode; the split is
  // byte-exact (markdown.md §2), so the shared autosave saves what the
  // source text says.
  const handleSourceChange = (text: string) => {
    notePresenceEdit(pageId)
    setSourceText(text)
    const { frontmatterRaw, contentMd } = splitFile(text)
    setState((prev) => (prev ? { ...prev, frontmatterRaw, markdown: contentMd } : prev))
  }

  // Properties panel edits (M3-T03b): PATCH /pages/{id}/properties through
  // the same save chain as autosave, so the version If-Match carries is the
  // freshest one. The response refreshes the page cache (tag chips) and the
  // screen state; the signature guard is updated so the autosave effect does
  // not immediately PUT the same content back.
  const patchProperties = (set: Record<string, unknown>, unset: string[]) => {
    if (!pageId) return
    saveChain.current = saveChain.current.then(async () => {
      let current = stateRef.current
      if (!current) return
      // Save pending edits first: the patch response replaces the
      // front-matter and would otherwise overwrite unsaved source edits.
      if (signatureOf(current) !== savedSig.current) {
        clearTimeout(debounce.current)
        if (!(await runSave(current))) return
        current = stateRef.current
        if (!current) return
      }
      try {
        const updated = await unwrap(
          api.PATCH('/pages/{pageId}/properties', {
            params: { path: { pageId }, header: { 'If-Match': `"${current.version}"` } },
            body: { set, unset },
          }),
        )
        const frontmatterRaw = updated.frontmatterRaw ?? ''
        const patched = { ...current, version: updated.version, frontmatterRaw }
        savedSig.current = signatureOf(patched)
        handledSig.current = savedSig.current
        const latest = stateRef.current
        // Front-matter typed while the request was in flight stays on screen
        // and is saved next.
        const typed = latest !== null && latest.frontmatterRaw !== current.frontmatterRaw
        const next = {
          version: updated.version,
          frontmatterRaw: typed ? latest.frontmatterRaw : frontmatterRaw,
        }
        if (latest) stateRef.current = { ...latest, ...next }
        setState((prev) => (prev ? { ...prev, ...next } : prev))
        // Source mode reads its text only on mount, so re-seed it.
        if (latest && !typed && sourceModeRef.current) {
          setSourceText(joinFile(frontmatterRaw, latest.markdown))
          setReloadKey((key) => key + 1)
        }
        queryClient.setQueryData(queryKeys.page(pageId), updated)
        setSaveStatus('saved')
        queryClient.invalidateQueries({ queryKey: queryKeys.spaces })
      } catch {
        setSaveStatus('offline')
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

  if (!pageId) return null
  if (isLoading) return <p className="p-6 text-sm text-text-muted">Loading…</p>
  if (isError || !page) return <p className="p-6 text-sm text-text-muted">Could not load page.</p>
  if (!state) return <p className="p-6 text-sm text-text-muted">Loading…</p>

  const handleLinkSearch = async (q: string) => {
    const suggestions = await unwrap(api.GET('/pages/suggest', { params: { query: { q } } }))
    const spaces =
      queryClient.getQueryData<components['schemas']['Space'][]>(queryKeys.spaces) ?? []
    return suggestions.items.map((item) => ({
      id: item.id,
      title: item.title,
      spaceName: spaces.find((space) => space.id === item.spaceId)?.name ?? '',
    }))
  }

  const handleCreatePage = async (title: string) => {
    const created = await unwrap(
      api.POST('/pages', {
        body: {
          spaceId: page.spaceId,
          parentId: page.parentId ?? null,
          title,
        },
      }),
    )
    resolveMap.current.set(created.id, { title: created.title, exists: true })
    queryClient.invalidateQueries({ queryKey: queryKeys.spaces })
    return { id: created.id, title: created.title, spaceName: '' }
  }

  const focusEditor = () => {
    const view = document.querySelector<HTMLElement>('[data-testid="thicket-editor"] .ProseMirror')
    view?.focus()
  }

  // After a restore: the saved state is authoritative; drop the draft and
  // remount the editor from a fresh fetch, like the conflict reload.
  const afterRestore = () => {
    if (!pageId) return
    clearDraft(pageId)
    setRejected(null)
    setHistoryOpen(false)
    queryClient.removeQueries({ queryKey: queryKeys.page(pageId) })
    setState(null)
    skipFirstChange.current = true
    setReloadKey((key) => key + 1)
    setSaveStatus('saved')
  }

  // Conflict Compare (frontend.md §6): fetch the saved version and diff it
  // against the local unsaved text.
  const openCompare = () => {
    if (!pageId) return
    void unwrap(api.GET('/pages/{pageId}', { params: { path: { pageId } } }))
      .then((latest) => {
        setTheirsContent(latest.contentMd)
        setCompareOpen(true)
      })
      .catch(() => undefined)
  }

  const reloadTheirs = () => {
    clearDraft(pageId)
    setRejected(null)
    setConflictOpen(false)
    // Re-fetch the server representation and remount the editor with it.
    queryClient.removeQueries({ queryKey: queryKeys.page(pageId) })
    setState(null)
    skipFirstChange.current = true
    setReloadKey((key) => key + 1)
    setSaveStatus('saved')
  }

  const keepMine = () => {
    const current = stateRef.current
    if (!current) return
    setConflictOpen(false)
    saveChain.current = saveChain.current.then(async () => {
      // Re-save over the new version: fetch it, then PUT with its version.
      // The PUT response carries the fresh version; keeping that (not the
      // pre-fetch) stops the next autosave from conflicting again.
      try {
        const latest = (await unwrap(
          api.GET('/pages/{pageId}', { params: { path: { pageId } } }),
        )) as components['schemas']['Page']
        const saved = await savePage(pageId, latest.version, {
          title: current.title,
          icon: current.icon,
          frontmatterRaw: current.frontmatterRaw,
          contentMd: current.markdown,
        })
        markSaved(current, saved.version)
        queryClient.setQueryData(queryKeys.page(pageId), saved)
        clearDraft(pageId)
        setSaveStatus('saved')
        queryClient.invalidateQueries({ queryKey: queryKeys.spaces })
      } catch {
        setSaveStatus('offline')
      }
    })
  }

  return (
    <main className="mx-auto flex max-w-3xl flex-col gap-3 p-6" data-testid="page-screen">
      <div className="flex items-center gap-2">
        <div className="relative">
          <button
            type="button"
            aria-label="Change icon"
            data-testid="page-icon-button"
            className="text-2xl"
            onClick={() => setIconPickerOpen((open) => !open)}
          >
            <span aria-hidden data-testid="page-icon">
              {state.icon ?? '📄'}
            </span>
          </button>
          {iconPickerOpen && (
            <EmojiPicker
              value={state.icon}
              onSelect={(icon) => setState({ ...state, icon })}
              onRemove={() => setState({ ...state, icon: null })}
              onClose={() => setIconPickerOpen(false)}
            />
          )}
        </div>
        <input
          aria-label="Page title"
          data-testid="page-title"
          className="w-full bg-transparent text-2xl font-semibold text-text outline-none"
          value={state.title}
          onChange={(event) => {
            notePresenceEdit(pageId)
            setState({ ...state, title: event.target.value })
          }}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              event.preventDefault()
              focusEditor()
            }
          }}
        />
        <Button
          variant="ghost"
          data-testid="history-button"
          className="shrink-0"
          onClick={() => setHistoryOpen(true)}
        >
          History
        </Button>
      </div>
      {pageTags(page.properties).length > 0 && (
        <div className="flex flex-wrap gap-1.5" data-testid="tag-chips">
          {pageTags(page.properties).map((tag) => (
            <Link
              key={tag}
              to={`/tags/${encodeURIComponent(tag)}`}
              data-testid={`tag-chip-${tag}`}
              className="rounded-control bg-bg-subtle px-2 py-0.5 text-xs text-text-muted hover:bg-bg-hover hover:text-text"
            >
              #{tag}
            </Link>
          ))}
        </div>
      )}
      <PropertiesPanel properties={page.properties} onPatch={patchProperties} />
      {typing.length > 0 && (
        <p className="text-xs text-text-muted" data-testid="presence-banner">
          {typing.length === 1
            ? `${typing[0].displayName} is also editing`
            : `${typing[0].displayName} and ${typing.length - 1} others are also editing`}
        </p>
      )}
      {rejected !== null && (
        <p role="alert" className="text-xs text-danger">
          Not saved. {rejected}
        </p>
      )}
      {sourceMode ? (
        <div key={reloadKey} data-testid="source-mode">
          <SourceMode value={sourceText} onChange={handleSourceChange} />
        </div>
      ) : (
        <div key={reloadKey}>
          <MilkdownEditor
            markdown={state.markdown}
            onChange={(markdown) => {
              notePresenceEdit(pageId)
              setState((prev) => (prev ? { ...prev, markdown } : prev))
            }}
            onLinkSearch={handleLinkSearch}
            onCreatePage={handleCreatePage}
            onUploadFile={async (file) => {
              const uploaded = await uploadFile(pageId, file)
              return {
                url: uploaded.url,
                filename: uploaded.filename,
                isImage: uploaded.mimeType.startsWith('image/'),
              }
            }}
            resolveLink={(id) => resolveMap.current.get(id)}
            resolveByTitle={(title) => linksMap.current.get(title.toLowerCase())}
            onNavigate={(id) => navigate(`/p/${id}`)}
          />
        </div>
      )}

      <BacklinksSection pageId={pageId} />

      <Dialog open={conflictOpen} onOpenChange={setConflictOpen}>
        <DialogContent>
          <DialogTitle>This page was changed elsewhere.</DialogTitle>
          <DialogDescription>Your version and the saved version have diverged.</DialogDescription>
          {compareOpen ? (
            <div className="mt-4 flex flex-col gap-2">
              {theirsContent !== null && state && (
                <DiffView oldText={theirsContent} newText={state.markdown} />
              )}
              <div className="flex justify-end">
                <Button
                  variant="ghost"
                  data-testid="conflict-compare-close"
                  onClick={() => setCompareOpen(false)}
                >
                  Back
                </Button>
              </div>
            </div>
          ) : (
            <div className="mt-4 flex justify-end gap-2">
              <Button variant="ghost" data-testid="conflict-compare" onClick={openCompare}>
                Compare
              </Button>
              <Button variant="ghost" onClick={reloadTheirs} data-testid="conflict-reload-theirs">
                Reload theirs
              </Button>
              <Button onClick={keepMine} data-testid="conflict-keep-mine">
                Keep mine
              </Button>
            </div>
          )}
        </DialogContent>
      </Dialog>

      <HistoryDrawer
        pageId={pageId}
        open={historyOpen}
        onClose={() => setHistoryOpen(false)}
        currentContent={state.markdown}
        version={state.version}
        onRestored={afterRestore}
      />
    </main>
  )
}
