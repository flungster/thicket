import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Button } from '../../components/ui/button'
import { PageIcon } from '../../components/page-icon'
import { IconTip } from '../../components/ui/tooltip'
import { Skeleton } from '../../components/ui/skeleton'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { queryKeys } from '../../api/query-key'
import type { components } from '../../api/schema'
import {
  MilkdownEditor,
  type EditorHandle,
  type EditorMenuRequest,
  type SelectionContext,
} from '@thicket/editor'
import { Link, useParams, useNavigate } from 'react-router'
import { createPage, fetchPage, suggestPages, uploadFile, usePage } from './api'
import { useHistoryRequest } from './history-request'
import { useCanEdit, useSpaces } from '../spaces/api'
import { useBreadcrumbs } from '../../components/layout/breadcrumbs'
import { BacklinksSection } from './backlinks'
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuTrigger,
} from '../../components/ui/context-menu'
import { EmojiPicker } from './emoji-picker'
import { PropertiesPanel } from './properties-panel'
import { SubpagesSection } from '../collections/subpages'
import { ViewTabs } from '../collections/view-tabs'
import { EmbeddedCollectionView } from '../collections/embedded-view'
import { CollectionViewPickerDialog } from '../collections/view-picker'
import { cn } from '../../lib/cn'
import { usePageTitle } from '../../lib/use-page-title'
import { usePageSave } from './use-page-save'
import { SourceMode } from './source-mode'
import { BlockMenuItems } from './block-menu'
import { ImageMenuItems } from './image-menu'
import { LinkMenuItems } from './link-menu'
import { TableColMenuItems, TableRowMenuItems } from './table-menu'
import { LinkDialog } from './link-dialog'
import { SelectionToolbar } from './selection-toolbar'
import { joinFile, splitFile } from './source-split'
import { DiffView } from '../history/diff-view'
import { HistoryDrawer } from '../history/history-drawer'
import { pageTags } from '../tags/tags'
import { usePresence } from '../presence/api'
import { notePresenceEdit } from '../presence/store'

/** Resolved `[[Title|uuid]]` targets in the content (markdown.md §3.1). */
const WIKI_ID_RE =
  /\[\[[^[\]\n|]*\|([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\]\]/g

/** Everything a conflict can be about, as one text. */
function comparable(title: string, frontmatterRaw: string | null | undefined, markdown: string) {
  return `Title: ${title}\n${joinFile(frontmatterRaw ?? '', markdown)}`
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
  const { data: page, isLoading, isError, isFetchedAfterMount, fetchStatus } = usePage(pageId ?? '')
  // A cached copy only seeds the editor when there is no connection.
  const fresh = isFetchedAfterMount || fetchStatus === 'paused' ? page : undefined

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
  // History drawer (⌘⇧H, or the TopBar menu's History) and the conflict
  // dialog's Compare view.
  const [historyOpen, setHistoryOpen] = useState(false)
  // The TopBar menu asks for the drawer through a module store; only a change
  // after mount opens it, so navigating between pages stays quiet.
  const historyRequest = useHistoryRequest()
  const prevHistoryRequest = useRef(historyRequest)
  useEffect(() => {
    if (historyRequest === prevHistoryRequest.current) return
    prevHistoryRequest.current = historyRequest
    setHistoryOpen(true)
  }, [historyRequest])
  const [compareOpen, setCompareOpen] = useState(false)
  const [theirsContent, setTheirsContent] = useState<string | null>(null)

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

  // Wiki-link targets are fetched before the editors mount, so links render
  // resolved on the first paint.
  const prepare = (_page: unknown, markdown: string) => {
    const missing = wikiLinkIds(markdown).filter((id) => !resolveMap.current.has(id))
    if (missing.length === 0) return undefined
    return Promise.allSettled(
      missing.map((id) =>
        fetchPage(id)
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
    })
  }

  const editorRef = useRef<EditorHandle>(null)
  const { isLoading: roleLoading, canEdit } = useCanEdit(page?.spaceId)

  // Selection toolbar (FE§8.4): the editor reports the selection's bounding
  // box; the toolbar draws above it. Null once the selection collapses. The
  // in-table flag hides its Turn into button (R9-F03).
  const [selectionRect, setSelectionRect] = useState<DOMRect | null>(null)
  const [selectionContext, setSelectionContext] = useState<SelectionContext>({ inTable: false })

  // Block menu (FE§8.1, §8.3): the editor reports what should get a menu;
  // the app opens its Block menu at the request point. The zero-sized trigger
  // span below is the Radix anchor — a contextmenu event dispatched on it
  // opens the menu at those coordinates. The trigger does not wrap the
  // editor, so a long press on editor text stays native (FE§8.2).
  const blockMenuTriggerRef = useRef<HTMLSpanElement>(null)
  // Code block is left out of the Block menu where it cannot run (Q-044).
  const [blockMenuNoCode, setBlockMenuNoCode] = useState(false)
  const linkMenuTriggerRef = useRef<HTMLSpanElement>(null)
  const imageMenuTriggerRef = useRef<HTMLSpanElement>(null)
  const tableRowMenuTriggerRef = useRef<HTMLSpanElement>(null)
  const tableColMenuTriggerRef = useRef<HTMLSpanElement>(null)
  /** Opens the menu anchored at `ref` at the request point. */
  const openMenuAt = (ref: RefObject<HTMLSpanElement | null>, x: number, y: number) => {
    ref.current?.dispatchEvent(
      new MouseEvent('contextmenu', {
        bubbles: true,
        cancelable: true,
        clientX: x,
        clientY: y,
        view: window,
      }),
    )
  }
  const handleBlockMenu = (request: EditorMenuRequest) => {
    // A link gets the Link menu (FE§8.3); its href travels in state so the
    // menu items read it when they mount with the menu.
    if (request.kind === 'link') {
      if (request.href === undefined) return
      setLinkMenuHref(request.href)
      openMenuAt(linkMenuTriggerRef, request.x, request.y)
      return
    }
    // An image gets the Image menu (FE§8.3, V1.1-T14).
    if (request.kind === 'image') {
      if (request.src === undefined) return
      setImageMenuSrc(request.src)
      openMenuAt(imageMenuTriggerRef, request.x, request.y)
      return
    }
    // A table row/column gets its menu from the editor's handles
    // (FE§8.3, V1.1-T16b): the ops the request carries are the ones the
    // editor can run; a menu with nothing in it does not open (FE§8.2).
    if (request.kind === 'table-row' || request.kind === 'table-col') {
      const ops = request.tableOps ?? []
      if (ops.length === 0) return
      setTableMenuOps({ kind: request.kind, ops })
      openMenuAt(
        request.kind === 'table-row' ? tableRowMenuTriggerRef : tableColMenuTriggerRef,
        request.x,
        request.y,
      )
      return
    }
    if (request.kind !== 'block') return
    setBlockMenuNoCode(request.noCodeBlock === true)
    openMenuAt(blockMenuTriggerRef, request.x, request.y)
  }

  // Link dialog and Link menu (FE§8.3 Link, §8.4, V1.1-T13b). The dialog
  // saves through EditorHandle.run('setLink', href); editing starts from the
  // href the menu request carried.
  const [linkMenuHref, setLinkMenuHref] = useState<string | null>(null)
  const [linkDialogOpen, setLinkDialogOpen] = useState(false)
  const [linkDialogHref, setLinkDialogHref] = useState('')

  // Image menu (FE§8.3 Image, V1.1-T14): the src travels in state the same
  // way the link href does; Remove image runs 'deleteImage' on the selection
  // the editor pointed at the image.
  const [imageMenuSrc, setImageMenuSrc] = useState<string | null>(null)

  // Table row/column menus (FE§8.3, V1.1-T16b): which menu kind and the ops
  // the editor reported travel in state; the items run 'table:<op>' on the
  // selection the handle placed.
  const [tableMenuOps, setTableMenuOps] = useState<{
    kind: 'table-row' | 'table-col'
    ops: string[]
  } | null>(null)

  // ⌘K opens the link dialog while editor text is selected; otherwise the
  // quick switcher keeps it (FE§8.4). The capture-phase listener wins over
  // the switcher's document-level one for this case.
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || event.altKey || event.key.toLowerCase() !== 'k') {
        return
      }
      if (selectionRect === null) return
      event.preventDefault()
      event.stopPropagation()
      // R9-F16: prefill with the link's own address when editing it.
      setLinkDialogHref(editorRef.current?.linkAtSelection() ?? '')
      setLinkDialogOpen(true)
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [selectionRect])

  // R9-F22: the toolbar is fixed and only re-reports on selection change, so
  // scrolling strands it; hide instead. Scroll events do not bubble — capture.
  useEffect(() => {
    const hide = () => setSelectionRect(null)
    window.addEventListener('scroll', hide, true)
    return () => window.removeEventListener('scroll', hide, true)
  }, [])

  // M5-T08b: the "Collection view" slash item opens the picker; the promise
  // resolves when the picker picks a collection view or closes.
  const [embedPickerOpen, setEmbedPickerOpen] = useState(false)
  const embedPickRef = useRef<
    ((picked: { collectionId: string; viewId: string } | null) => void) | null
  >(null)

  const save = usePageSave(pageId ?? '', fresh, {
    prepare,
    onLinks: applyLinks,
    // The editors read their text on mount only, so remount them.
    onReplaced: (doc) => {
      setSourceText(joinFile(doc.frontmatterRaw, doc.markdown))
      if (sourceModeRef.current) setReloadKey((key) => key + 1)
    },
  })
  const { state, conflictOpen, setConflictOpen, rejected } = save

  // Source-mode toggle (⌘/Ctrl /, frontend.md §5). Entering seeds the
  // CodeMirror text from the stored front-matter and body; leaving relies on
  // handleSourceChange having kept state in sync, remounts the editor and
  // saves at once so the page reloads with the edited properties.
  const toggleSourceMode = () => {
    if (!state) return
    if (!sourceMode) {
      // The editor may still hold text it has not reported yet.
      editorRef.current?.flush()
      const doc = save.latest() ?? state
      setSourceText(joinFile(doc.frontmatterRaw, doc.markdown))
      setSourceMode(true)
      return
    }
    setSourceMode(false)
    setReloadKey((key) => key + 1)
    save.flush()
  }
  // Leaving the page saves what is still pending. Closing the tab only drafts
  // it: a request sent during unload may or may not arrive. A layout effect
  // runs while the editor's handle is still attached.
  const leaveRef = useRef(save)
  leaveRef.current = save
  useLayoutEffect(() => {
    const onPageHide = () => {
      editorRef.current?.flush()
      leaveRef.current.keepDraft()
    }
    window.addEventListener('pagehide', onPageHide)
    return () => {
      window.removeEventListener('pagehide', onPageHide)
      editorRef.current?.flush()
      leaveRef.current.flush()
    }
  }, [])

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
    save.edit({ frontmatterRaw, markdown: contentMd })
  }

  // "Space / Parent / Page" in the TopBar (FE§3).
  const { setCrumbs } = useBreadcrumbs()
  const space = useSpaces().data?.find((candidate) => candidate.id === page?.spaceId)
  const title = state?.title
  useEffect(() => {
    if (!page) return
    setCrumbs([
      ...(space ? [{ label: space.name, to: `/s/${space.slug}` }] : []),
      ...(page.breadcrumbs ?? []).map((crumb) => ({
        label: crumb.title || 'Untitled',
        to: `/p/${crumb.id}`,
        icon: crumb.icon,
        isCollection: crumb.isCollection,
      })),
      {
        label: (title ?? page.title) || 'Untitled',
        icon: page.icon,
        isCollection: page.isCollection,
      },
    ])
  }, [page, space, title])
  useEffect(() => () => setCrumbs([]), [])
  // FE§8.5: the tab title is "<page title> · Thicket".
  usePageTitle(title ?? page?.title)

  if (!pageId) return null
  if (isLoading) return <Skeleton className="p-6" />
  // A failed refetch must not take an open editor away.
  if (!page || (isError && !state))
    return <p className="p-6 text-sm text-text-muted">Could not load page.</p>
  // The editors take their read-only state on mount.
  if (!state || roleLoading) return <Skeleton className="p-6" />

  const handleLinkSearch = async (q: string) => {
    const suggestions = await suggestPages(q)
    const spaces =
      queryClient.getQueryData<components['schemas']['Space'][]>(queryKeys.spaces) ?? []
    return suggestions.map((item) => ({
      id: item.id,
      title: item.title,
      spaceName: spaces.find((space) => space.id === item.spaceId)?.name ?? '',
    }))
  }

  const handleCreatePage = async (title: string) => {
    const created = await createPage({
      spaceId: page.spaceId,
      parentId: page.parentId ?? null,
      title,
    })
    resolveMap.current.set(created.id, { title: created.title, exists: true })
    queryClient.invalidateQueries({ queryKey: queryKeys.spaces })
    return { id: created.id, title: created.title, spaceName: '' }
  }

  const focusEditor = () => {
    const view = document.querySelector<HTMLElement>('[data-testid="thicket-editor"] .ProseMirror')
    view?.focus()
  }

  // Conflict Compare (frontend.md §6): fetch the saved version and diff it
  // against the local unsaved text.
  const openCompare = () => {
    if (!pageId) return
    void fetchPage(pageId)
      .then((latest) => {
        setTheirsContent(comparable(latest.title, latest.frontmatterRaw, latest.contentMd))
        setCompareOpen(true)
      })
      .catch(() => undefined)
  }

  return (
    <main
      className={cn('mx-auto flex flex-col gap-3 p-6', !page.isCollection && 'max-w-3xl')}
      data-testid="page-screen"
    >
      <div className="flex items-center gap-2">
        <div className="relative">
          <IconTip label="Change icon">
            <button
              type="button"
              aria-label="Change icon"
              disabled={!canEdit}
              data-testid="page-icon-button"
              className="text-2xl"
              onClick={() => setIconPickerOpen((open) => !open)}
            >
              <span aria-hidden data-testid="page-icon">
                <PageIcon icon={state.icon} isCollection={page.isCollection} className="text-2xl" />
              </span>
            </button>
          </IconTip>
          {iconPickerOpen && (
            <EmojiPicker
              value={state.icon}
              onSelect={(icon) => save.edit({ icon })}
              onRemove={() => save.edit({ icon: null })}
              onClose={() => setIconPickerOpen(false)}
            />
          )}
        </div>
        <input
          aria-label="Page title"
          data-testid="page-title"
          className="w-full rounded-control bg-transparent text-[34px] font-semibold tracking-tight text-text outline-none focus-visible:ring-2 focus-visible:ring-accent"
          value={state.title}
          readOnly={!canEdit}
          onChange={(event) => {
            notePresenceEdit(pageId)
            save.edit({ title: event.target.value })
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
              className="rounded-full bg-raised px-2.5 py-0.5 text-xs text-text-muted hover:bg-bg-hover hover:text-text"
            >
              #{tag}
            </Link>
          ))}
        </div>
      )}
      <PropertiesPanel
        readOnly={!canEdit}
        properties={page.properties}
        onPatch={save.patchProperties}
        // Collection rows always show their properties (V1.2-T11).
        forceOpen={(page.breadcrumbs ?? []).at(-1)?.isCollection === true}
      />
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
          <SourceMode readOnly={!canEdit} value={sourceText} onChange={handleSourceChange} />
        </div>
      ) : (
        <div key={reloadKey}>
          <MilkdownEditor
            handleRef={editorRef}
            readOnly={!canEdit}
            markdown={state.markdown}
            // Always wired: the editor declines block and link menus in a
            // read-only view but reports images, whose menu keeps the
            // view-only items (FE§8.2, §8.3 Image).
            onMenu={handleBlockMenu}
            onSelectionToolbar={
              canEdit
                ? (rect, context) => {
                    setSelectionRect(rect)
                    if (context !== undefined) setSelectionContext(context)
                  }
                : undefined
            }
            onChange={(markdown) => {
              notePresenceEdit(pageId)
              save.edit({ markdown })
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
            renderCollectionView={(collectionId, viewId) => (
              <EmbeddedCollectionView collectionId={collectionId} viewId={viewId} />
            )}
            onPickCollectionView={() =>
              new Promise((resolve) => {
                embedPickRef.current = resolve
                setEmbedPickerOpen(true)
              })
            }
          />
          <ContextMenu>
            <ContextMenuTrigger asChild>
              <span
                ref={blockMenuTriggerRef}
                aria-hidden="true"
                className="pointer-events-none absolute size-0"
              />
            </ContextMenuTrigger>
            <ContextMenuContent className="max-h-[var(--radix-context-menu-content-available-height)] overflow-y-auto">
              <BlockMenuItems
                noCodeBlock={blockMenuNoCode}
                onRun={(actionId) => editorRef.current?.run(actionId)}
              />
            </ContextMenuContent>
          </ContextMenu>
          <ContextMenu>
            <ContextMenuTrigger asChild>
              <span
                ref={linkMenuTriggerRef}
                aria-hidden="true"
                className="pointer-events-none absolute size-0"
              />
            </ContextMenuTrigger>
            <ContextMenuContent>
              <LinkMenuItems
                href={linkMenuHref ?? ''}
                canEdit={canEdit}
                onEdit={() => {
                  // Open the dialog after the menu's dismiss layer is gone:
                  // a menu closing and a dialog mounting in the same commit
                  // leaks `pointer-events: none` onto the body in Radix.
                  const href = linkMenuHref ?? ''
                  setTimeout(() => {
                    setLinkDialogHref(href)
                    setLinkDialogOpen(true)
                  }, 0)
                }}
                onRemove={() => editorRef.current?.run('unsetLink')}
              />
            </ContextMenuContent>
          </ContextMenu>
          <ContextMenu>
            <ContextMenuTrigger asChild>
              <span
                ref={imageMenuTriggerRef}
                aria-hidden="true"
                className="pointer-events-none absolute size-0"
              />
            </ContextMenuTrigger>
            <ContextMenuContent>
              <ImageMenuItems
                src={imageMenuSrc ?? ''}
                canRemove={canEdit}
                onRemove={() => editorRef.current?.run('deleteImage')}
              />
            </ContextMenuContent>
          </ContextMenu>
          <ContextMenu>
            <ContextMenuTrigger asChild>
              <span
                ref={tableRowMenuTriggerRef}
                aria-hidden="true"
                className="pointer-events-none absolute size-0"
              />
            </ContextMenuTrigger>
            <ContextMenuContent>
              {tableMenuOps?.kind === 'table-row' && (
                <TableRowMenuItems
                  tableOps={tableMenuOps.ops}
                  onRun={(actionId) => editorRef.current?.run(actionId)}
                />
              )}
            </ContextMenuContent>
          </ContextMenu>
          <ContextMenu>
            <ContextMenuTrigger asChild>
              <span
                ref={tableColMenuTriggerRef}
                aria-hidden="true"
                className="pointer-events-none absolute size-0"
              />
            </ContextMenuTrigger>
            <ContextMenuContent>
              {tableMenuOps?.kind === 'table-col' && (
                <TableColMenuItems
                  tableOps={tableMenuOps.ops}
                  onRun={(actionId) => editorRef.current?.run(actionId)}
                />
              )}
            </ContextMenuContent>
          </ContextMenu>
          <SelectionToolbar
            rect={selectionRect}
            {...selectionContext}
            onRun={(actionId) => editorRef.current?.run(actionId)}
            onLink={() => {
              // R9-F16: prefill with the link's own address when editing it.
              setLinkDialogHref(editorRef.current?.linkAtSelection() ?? '')
              setLinkDialogOpen(true)
            }}
          />
          <LinkDialog
            open={linkDialogOpen}
            initialHref={linkDialogHref}
            onOpenChange={setLinkDialogOpen}
            onSave={(href) => editorRef.current?.run('setLink', href)}
          />
        </div>
      )}

      {/* FE§3: a collection's body sits between the title and the view tabs;
          it uses the full width, and its rows live in the views, not in a
          subpage list. */}
      {page.isCollection ? (
        <ViewTabs pageId={page.id} spaceId={page.spaceId} />
      ) : (
        <SubpagesSection page={page} />
      )}

      <CollectionViewPickerDialog
        open={embedPickerOpen}
        onOpenChange={(open) => {
          if (!open) {
            embedPickRef.current?.(null)
            embedPickRef.current = null
          }
          setEmbedPickerOpen(open)
        }}
        onPick={(picked) => {
          embedPickRef.current?.(picked)
          embedPickRef.current = null
        }}
      />

      <BacklinksSection pageId={pageId} />

      <Dialog open={conflictOpen} onOpenChange={setConflictOpen}>
        <DialogContent className={compareOpen ? 'max-w-4xl' : undefined}>
          <DialogTitle>This page was changed elsewhere.</DialogTitle>
          <DialogDescription>Your version and the saved version have diverged.</DialogDescription>
          {rejected !== null && (
            <p role="alert" className="mt-2 text-xs text-danger">
              Not saved. {rejected}
            </p>
          )}
          {compareOpen ? (
            <div className="mt-4 flex flex-col gap-2">
              {theirsContent !== null && state && (
                <DiffView
                  oldText={theirsContent}
                  newText={comparable(state.title, state.frontmatterRaw, state.markdown)}
                  sides={['Saved version', 'Your version']}
                />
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
              <Button variant="ghost" onClick={save.reload} data-testid="conflict-reload-theirs">
                Reload theirs
              </Button>
              <Button onClick={save.keepMine} data-testid="conflict-keep-mine">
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
        canRestore={canEdit}
        onRestored={() => {
          setHistoryOpen(false)
          save.reload()
        }}
      />
    </main>
  )
}
