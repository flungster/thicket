import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { ApiError, api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import type { components } from '../../api/schema'
import { MilkdownEditor } from '@thicket/editor'
import { useParams, useNavigate } from 'react-router'
import { savePage, uploadFile, usePage } from './api'
import { clearDraft, readDraft, writeDraft } from './draft'
import { setSaveStatus } from './save-status'
import { EmojiPicker } from './emoji-picker'

/** Debounce before the first autosave attempt (frontend.md §6). */
const AUTOSAVE_DEBOUNCE_MS = 1_000
/** Delay before retrying a save that failed for a non-conflict reason. */
const RETRY_DELAY_MS = 5_000

interface ScreenState {
  title: string
  markdown: string
  version: number
  icon: string | null
  frontmatterRaw: string
}

/**
 * The page screen (M1-T11b): title field, icon slot, editor and autosave.
 * Saves are serialized through a promise chain and carry If-Match; a 409
 * opens the conflict dialog, network failures keep a localStorage draft and
 * retry. Unsaved edits are mirrored to the draft on every change.
 */
export function PageScreen() {
  const { pageId } = useParams<{ pageId: string }>()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { data: page, isLoading, isError } = usePage(pageId ?? '')

  const [state, setState] = useState<ScreenState | null>(null)
  const [conflictOpen, setConflictOpen] = useState(false)
  const [iconPickerOpen, setIconPickerOpen] = useState(false)
  const [reloadKey, setReloadKey] = useState(0)

  // Latest state for the debounced/serialized save chain.
  const stateRef = useRef<ScreenState | null>(null)
  stateRef.current = state
  const skipFirstChange = useRef(true)
  const handledSig = useRef<string | null>(null)
  const debounce = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const saveChain = useRef<Promise<void>>(Promise.resolve())

  // Seed from the server once, preferring a surviving draft. A restored
  // draft is unsaved work: the autosave effect must not skip its first
  // change, so the restored content gets pushed to the server.
  useEffect(() => {
    if (!page || state || !pageId) return
    const draft = readDraft(pageId)
    skipFirstChange.current = !draft
    handledSig.current = null
    setState({
      title: draft?.title ?? page.title,
      markdown: draft?.contentMd ?? page.contentMd,
      version: page.version,
      icon: page.icon ?? null,
      frontmatterRaw: page.frontmatterRaw ?? '',
    })
  }, [page, state, pageId])

  const runSave = (current: ScreenState | null): Promise<void> => {
    if (!current || !pageId) return Promise.resolve()
    setSaveStatus('saving')
    return savePage(pageId, current.version, {
      title: current.title,
      icon: current.icon,
      frontmatterRaw: current.frontmatterRaw,
      contentMd: current.markdown,
    })
      .then((updated) => {
        // Serialized saves mean state.version is still current.version here.
        setState((prev) => (prev ? { ...prev, version: updated.version } : prev))
        clearDraft(pageId)
        setSaveStatus('saved')
        queryClient.invalidateQueries({ queryKey: queryKeys.spaces })
      })
      .catch((error: unknown) => {
        if (error instanceof ApiError && error.status === 409) {
          setSaveStatus('conflict')
          setConflictOpen(true)
          return
        }
        // Offline or server error: keep the draft and retry later.
        writeDraft(pageId, { title: current.title, contentMd: current.markdown })
        setSaveStatus('offline')
        setTimeout(() => {
          saveChain.current = saveChain.current.then(() => runSave(stateRef.current))
        }, RETRY_DELAY_MS)
      })
  }

  // Autosave: mirror to the draft immediately, save after the debounce.
  // Version bumps from a completed save must not re-trigger the effect,
  // hence the content signature guard.
  useEffect(() => {
    if (!state || !pageId) return
    const signature = `${state.icon ?? ''}\n${state.title}\n${state.markdown}`
    if (signature === handledSig.current) return
    handledSig.current = signature
    if (skipFirstChange.current) {
      skipFirstChange.current = false
      return
    }
    if (conflictOpen) return
    writeDraft(pageId, { title: state.title, contentMd: state.markdown })
    clearTimeout(debounce.current)
    debounce.current = setTimeout(() => {
      saveChain.current = saveChain.current.then(() => runSave(stateRef.current))
    }, AUTOSAVE_DEBOUNCE_MS)
    return () => clearTimeout(debounce.current)
  }, [state, pageId, conflictOpen])

  if (!pageId) return null
  if (isLoading) return <p className="p-6 text-sm text-text-muted">Loading…</p>
  if (isError || !page) return <p className="p-6 text-sm text-text-muted">Could not load page.</p>
  if (!state) return null

  const focusEditor = () => {
    const view = document.querySelector<HTMLElement>('[data-testid="thicket-editor"] .ProseMirror')
    view?.focus()
  }

  const reloadTheirs = () => {
    clearDraft(pageId)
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
        setState((prev) => (prev ? { ...prev, version: saved.version } : prev))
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
          onChange={(event) => setState({ ...state, title: event.target.value })}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              event.preventDefault()
              focusEditor()
            }
          }}
        />
      </div>
      <div key={reloadKey}>
        <MilkdownEditor
          markdown={state.markdown}
          onChange={(markdown) => setState((prev) => (prev ? { ...prev, markdown } : prev))}
          onLinkSearch={async () => []}
          onUploadFile={async (file) => {
            const uploaded = await uploadFile(pageId, file)
            return {
              url: uploaded.url,
              filename: uploaded.filename,
              isImage: uploaded.mimeType.startsWith('image/'),
            }
          }}
          resolveLink={() => undefined}
          onNavigate={(id) => navigate(`/p/${id}`)}
        />
      </div>

      <Dialog open={conflictOpen} onOpenChange={setConflictOpen}>
        <DialogContent>
          <DialogTitle>This page was changed elsewhere.</DialogTitle>
          <DialogDescription>Your version and the saved version have diverged.</DialogDescription>
          <div className="mt-4 flex justify-end gap-2">
            <Button variant="ghost" onClick={reloadTheirs} data-testid="conflict-reload-theirs">
              Reload theirs
            </Button>
            <Button onClick={keepMine} data-testid="conflict-keep-mine">
              Keep mine
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </main>
  )
}
