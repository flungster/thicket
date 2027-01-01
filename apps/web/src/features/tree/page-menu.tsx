import { useRef, useState } from 'react'
import type { components } from '../../api/schema'
import { useToast } from '../../components/ui/toast'
import type { PageActionOps } from '../actions/registry'
import { useConvertToCollection } from '../collections/api'
import { ExportDialog } from '../importexport/export-dialog'
import { ImportDialog } from '../importexport/import-dialog'
import { useFavoriteToggle } from '../favorites/api'
import { MoveDialog } from './move-dialog'
import { TurnBackDialog } from './turn-back-dialog'
import { useDeletePage, useDuplicatePage } from './api'

type PageSummary = components['schemas']['PageSummary']

/**
 * The shared state and operations behind one page's Page menu (FE§8.3): the
 * tree rows run PAGE_MENU against it and the TopBar runs TOPBAR_PAGE_MENU.
 * Only what differs per surface is passed in: how a subpage is created, where
 * rename focus lands once the menu closes (R9-F06), what follows a delete,
 * and History — which belongs to the TopBar menu (FE§8.3), so it defaults to
 * nothing. `page` is null only while the TopBar query loads; then that menu
 * renders nothing and none of these ops are reached.
 */
export function usePageMenuActions({
  page,
  createSubpage = () => {},
  performRename = () => {},
  onDeleted = () => {},
  openHistory = () => {},
  addProperty = () => {},
}: {
  page: PageSummary | null
  /** Tree rows expand their branch; the TopBar navigates to the child. */
  createSubpage?: () => void
  /** Runs once the menu closes and releases focus: tree rows open their rename field, the TopBar focuses the page title. */
  performRename?: () => void
  /** The TopBar leaves the space root after a delete; tree rows stay. */
  onDeleted?: () => void
  /** The TopBar menu lists History (FE§8.3); the tree's does not, so it keeps this default. */
  openHistory?: () => void
  /** The TopBar menu lists Add property (V1.2-T11); the tree's does not. */
  addProperty?: () => void
}) {
  const deletePage = useDeletePage()
  const duplicatePage = useDuplicatePage()
  const convert = useConvertToCollection()
  const favoriteToggle = useFavoriteToggle()
  const { toast } = useToast()
  const [moving, setMoving] = useState(false)
  const [exporting, setExporting] = useState(false)
  const [importing, setImporting] = useState(false)
  const [confirmingBack, setConfirmingBack] = useState(false)

  // Rename is shown only once the menu has let go of focus, which would
  // otherwise return to the trigger and close it again (R9-F06).
  const renameChosen = useRef(false)

  const ops: PageActionOps = {
    notify: toast,
    createSubpage,
    startRename: () => {
      renameChosen.current = true
    },
    duplicatePage: () => page && duplicatePage.mutate(page.id),
    openMove: () => setMoving(true),
    toggleFavorite: (favorite) => page && favoriteToggle.mutate({ pageId: page.id, favorite }),
    turnIntoCollection: () =>
      page &&
      convert.mutate({ pageId: page.id }, { onError: () => toast('Could not convert page') }),
    turnBackIntoPage: () => setConfirmingBack(true),
    openExport: () => setExporting(true),
    openImport: () => setImporting(true),
    deletePage: () =>
      page &&
      deletePage.mutate(page.id, {
        onSuccess: onDeleted,
        onError: () => toast('Could not delete page'),
      }),
    openHistory,
    addProperty,
  }

  // Runs when the menu closes, before focus returns to its trigger.
  const afterMenuClose = (event: Event) => {
    if (!renameChosen.current) return
    renameChosen.current = false
    event.preventDefault()
    performRename()
  }

  // The dialogs the menu state drives; render them once next to the menu.
  const dialogs = page ? (
    <>
      {moving && <MoveDialog node={page} onClose={() => setMoving(false)} />}
      {exporting && (
        <ExportDialog
          target={{ kind: 'page', pageId: page.id }}
          onClose={() => setExporting(false)}
        />
      )}
      {importing && (
        <ImportDialog
          target={{ kind: 'page', pageId: page.id }}
          onClose={() => setImporting(false)}
        />
      )}
      <TurnBackDialog
        pageId={page.id}
        open={confirmingBack}
        onClose={() => setConfirmingBack(false)}
      />
    </>
  ) : null

  return { ops, dialogs, afterMenuClose }
}
