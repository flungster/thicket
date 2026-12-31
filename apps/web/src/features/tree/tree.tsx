import { useChildren, useCreatePage, useDeletePage, useDuplicatePage, useRenamePage } from './api'
import { TreeDndContext, useTreeDrop } from './dnd'
import { MoveDialog } from './move-dialog'
import { useDraggable, useDroppable } from '@dnd-kit/core'
import { cn } from '../../lib/cn'
import type { components } from '../../api/schema'
import { useToast } from '../../components/ui/toast'
import { Button } from '../../components/ui/button'
import { Input } from '../../components/ui/input'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { useConvertToCollection, useTurnBackIntoPage } from '../collections/api'
import { ExportDialog } from '../importexport/export-dialog'
import { ImportDialog } from '../importexport/import-dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu'
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
} from '../../components/ui/context-menu'
import { ActionMenuItems } from '../actions/action-menu-items'
import {
  PAGE_ACTIONS,
  PAGE_MENU,
  resolveMenu,
  type PageActionOps,
  type PageActionTarget,
} from '../actions/registry'
import { useFavoriteToggle, useFavorites } from '../favorites/api'
import { useCanEdit } from '../spaces/api'
import { ChevronDown, ChevronRight, MoreHorizontal, Plus } from 'lucide-react'
import { memo, useCallback, useRef, useState } from 'react'
import { Link } from 'react-router'
import { PageIcon } from '../../components/page-icon'

type PageSummary = components['schemas']['PageSummary']

/**
 * The page tree of one space. Rows lazy-load their children on expand and
 * support keyboard navigation per specs/frontend.md §7: arrow keys move
 * and fold, Enter opens.
 */
export function SpaceTree({ spaceId }: { spaceId: string }) {
  const [expanded, setExpanded] = useState<Set<string>>(loadExpanded)

  // Stable so memoized rows do not re-render when the tree data refreshes.
  const toggle = useCallback((key: string) => {
    setExpanded((prev) => {
      const next = new Set(prev)
      if (next.has(key)) next.delete(key)
      else next.add(key)
      saveExpanded(next)
      return next
    })
  }, [])

  const { data, isLoading, isError } = useChildren(spaceId)
  const onDrop = useTreeDrop(spaceId)
  if (isLoading) return <p className="px-2 text-sm text-text-muted">Loading…</p>
  if (isError) return <p className="px-2 text-sm text-text-muted">Could not load pages.</p>
  if (!data || data.length === 0) {
    return <p className="px-2 py-1 text-sm text-text-muted">No pages yet</p>
  }

  return (
    <TreeDndContext onDrop={onDrop}>
      <ul role="tree" aria-label="Pages" className="ml-1 flex flex-col" data-testid="page-tree">
        {data.map((node) => (
          <TreeNode
            key={node.id}
            spaceId={spaceId}
            node={node}
            depth={0}
            expanded={expanded}
            onToggle={toggle}
          />
        ))}
      </ul>
    </TreeDndContext>
  )
}

// Memoized: a tree refetch after a save must re-render only the row whose
// data changed, not every row (each row carries dnd and mutation observers).
const TreeNode = memo(function TreeNode({
  spaceId,
  node,
  depth,
  expanded,
  onToggle,
}: {
  spaceId: string
  node: PageSummary
  depth: number
  expanded: Set<string>
  onToggle: (key: string) => void
}) {
  const isOpen = expanded.has(node.id)
  const createPage = useCreatePage()
  const { toast } = useToast()
  const [renaming, setRenaming] = useState(false)
  const [draft, setDraft] = useState(node.title)
  const renamePage = useRenamePage()

  const startRename = () => {
    setDraft(node.title)
    setRenaming(true)
  }

  const submitRename = () => {
    setRenaming(false)
    const title = draft.trim()
    if (!title || title === node.title) return
    renamePage.mutate({ id: node.id, title }, { onError: () => toast('Could not rename page') })
  }

  const addChild = () => {
    createPage.mutate(
      { spaceId, parentId: node.id, title: 'Untitled' },
      {
        onSuccess: (page) => {
          if (!expanded.has(node.id)) onToggle(node.id)
          toast('Page created', page.title)
        },
        onError: () => toast('Could not create page'),
      },
    )
  }

  // The row's page menu (FE§8.3 Page): one target feeds the ⋯ dropdown and
  // the right-click menu; both render PAGE_MENU through ActionMenuItems.
  const deletePage = useDeletePage()
  const duplicatePage = useDuplicatePage()
  const convert = useConvertToCollection()
  const turnBack = useTurnBackIntoPage()
  const favoriteToggle = useFavoriteToggle()
  const { pages: favorites } = useFavorites()
  const { canEdit } = useCanEdit(spaceId)
  const [moving, setMoving] = useState(false)
  const [confirmingBack, setConfirmingBack] = useState(false)
  const [exporting, setExporting] = useState(false)
  const [importing, setImporting] = useState(false)
  const [menuOpen, setMenuOpen] = useState(false)
  // The rename field is shown once the menu has let go of focus, which would
  // otherwise go back to the trigger and close it again.
  const renameChosen = useRef(false)

  const ops: PageActionOps = {
    notify: toast,
    createSubpage: addChild,
    startRename: () => {
      renameChosen.current = true
    },
    duplicatePage: () => duplicatePage.mutate(node.id),
    openMove: () => setMoving(true),
    toggleFavorite: (favorite) => favoriteToggle.mutate({ pageId: node.id, favorite }),
    turnIntoCollection: () =>
      convert.mutate({ pageId: node.id }, { onError: () => toast('Could not convert page') }),
    turnBackIntoPage: () => setConfirmingBack(true),
    openExport: () => setExporting(true),
    openImport: () => setImporting(true),
    deletePage: () => deletePage.mutate(node.id, { onError: () => toast('Could not delete page') }),
    // History is a TopBar-menu action (FE§8.3); the tree menu never lists it.
    openHistory: () => {},
  }

  const target: PageActionTarget = {
    page: node,
    canEdit,
    isFavorite: favorites.some((page) => page.id === node.id),
    ops,
  }

  // FE§8.2: a menu with nothing in it does not open and hides its trigger.
  const menuEmpty = resolveMenu(PAGE_MENU, target, PAGE_ACTIONS).length === 0

  const afterMenuClose = (event: Event) => {
    if (!renameChosen.current) return
    renameChosen.current = false
    event.preventDefault()
    startRename()
  }

  // The row is both draggable and a drop target for reordering/re-parenting.
  const { listeners, setNodeRef, transform, isDragging } = useDraggable({
    id: node.id,
    data: { parentId: node.parentId ?? null },
  })
  const { setNodeRef: setDropRef, isOver } = useDroppable({
    id: node.id,
    data: { parentId: node.parentId ?? null },
  })

  // FE§3: collections are leaves — their own icon, no expand arrow. Their
  // children are rows, shown in the collection's views, never in the tree.
  const isCollection = node.isCollection

  return (
    <li role="none">
      <div
        // FE§8.2: Shift+right-click keeps the browser's menu, so the event
        // must not reach the app menu's trigger.
        onContextMenuCapture={(event) => {
          if (event.shiftKey) event.stopPropagation()
        }}
        onKeyDownCapture={(event) => {
          // FE§8.2: Shift+F10 opens the app menu; a synthetic contextmenu
          // at the row gives it the same position as a right-click.
          if (event.key !== 'F10' || !event.shiftKey) return
          const row = (event.target as HTMLElement).closest<HTMLElement>('[role="treeitem"]')
          if (!row) return
          event.preventDefault()
          const rect = row.getBoundingClientRect()
          row.dispatchEvent(
            new MouseEvent('contextmenu', {
              bubbles: true,
              cancelable: true,
              clientX: rect.left,
              clientY: rect.bottom,
            }),
          )
        }}
      >
        {/* modal={false} (R9-F01): a modal menu saves and restores the body's
            pointer-events in its own Radix scope; opening a dialog from an item
            corrupts that restore and left the app frozen until reload. */}
        <ContextMenu open={menuOpen} onOpenChange={setMenuOpen} modal={false}>
          {/* The trigger adds a span around the row; block display keeps the
              tree's layout intact. */}
          <ContextMenuTrigger className="block" disabled={menuEmpty}>
            <div
              ref={(el) => {
                setNodeRef(el)
                setDropRef(el)
              }}
              role="treeitem"
              aria-expanded={!isCollection && (node.hasChildren || isOpen) ? isOpen : undefined}
              aria-level={depth + 1}
              tabIndex={depth === 0 ? 0 : -1}
              data-page-id={node.id}
              className={cn(
                'group flex items-center gap-1 rounded-control py-0.5 pl-1 pr-1 text-sm text-text',
                'hover:bg-bg-hover focus-visible:outline focus-visible:outline-2 focus-visible:outline-accent',
                isDragging && 'opacity-50',
                isOver && 'bg-bg-hover',
              )}
              style={{
                marginLeft: depth * 12,
                transform: transform ? `translate3d(0, ${transform.y}px, 0)` : undefined,
              }}
              // Keys typed in the rename field or on a row's buttons are theirs.
              onKeyDown={(event) => {
                if (event.target === event.currentTarget) onTreeKeyDown(event)
              }}
              {...listeners}
            >
              {node.hasChildren && !isCollection ? (
                <button
                  type="button"
                  className="w-4 text-center text-text-muted"
                  aria-label={isOpen ? 'Collapse' : 'Expand'}
                  onClick={() => onToggle(node.id)}
                >
                  {isOpen ? (
                    <ChevronDown className="h-3.5 w-3.5" />
                  ) : (
                    <ChevronRight className="h-3.5 w-3.5" />
                  )}
                </button>
              ) : (
                <span className="w-4" />
              )}
              {renaming ? (
                <Input
                  className="w-40 flex-1"
                  value={draft}
                  aria-label="Page title"
                  data-testid="rename-input"
                  autoFocus
                  // Selecting text must not start a row drag.
                  onPointerDown={(event) => event.stopPropagation()}
                  onChange={(event) => setDraft(event.target.value)}
                  onBlur={submitRename}
                  onKeyDown={(event) => {
                    if (event.key === 'Enter') submitRename()
                    if (event.key === 'Escape') setRenaming(false)
                  }}
                />
              ) : (
                <Link to={`/p/${node.id}`} className="flex flex-1 items-center gap-1 truncate">
                  <PageIcon icon={node.icon} isCollection={isCollection} />
                  <span className="truncate">{node.title || 'Untitled'}</span>
                </Link>
              )}
              <span className="hidden gap-0.5 group-focus-within:flex group-hover:flex has-[[data-state=open]]:flex">
                <button
                  type="button"
                  className="rounded px-1 text-text-muted hover:text-text"
                  aria-label={`New page under ${node.title || 'Untitled'}`}
                  onClick={addChild}
                >
                  <Plus className="h-3.5 w-3.5" />
                </button>
                {!menuEmpty && (
                  <DropdownMenu>
                    <DropdownMenuTrigger
                      className="rounded px-1 text-text-muted hover:text-text"
                      aria-label={`Actions for ${node.title || 'Untitled'}`}
                    >
                      <MoreHorizontal className="h-4 w-4" aria-hidden />
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" onCloseAutoFocus={afterMenuClose}>
                      <ActionMenuItems
                        list={PAGE_MENU}
                        target={target}
                        actions={PAGE_ACTIONS}
                        item={DropdownMenuItem}
                        separator={DropdownMenuSeparator}
                      />
                    </DropdownMenuContent>
                  </DropdownMenu>
                )}
              </span>
            </div>
          </ContextMenuTrigger>
          {!menuEmpty && (
            <ContextMenuContent onCloseAutoFocus={afterMenuClose}>
              <ActionMenuItems
                list={PAGE_MENU}
                target={target}
                actions={PAGE_ACTIONS}
                item={ContextMenuItem}
                separator={ContextMenuSeparator}
              />
            </ContextMenuContent>
          )}
        </ContextMenu>
      </div>
      {moving && <MoveDialog node={node} onClose={() => setMoving(false)} />}
      {exporting && (
        <ExportDialog
          target={{ kind: 'page', pageId: node.id }}
          onClose={() => setExporting(false)}
        />
      )}
      {importing && (
        <ImportDialog
          target={{ kind: 'page', pageId: node.id }}
          onClose={() => setImporting(false)}
        />
      )}
      <Dialog open={confirmingBack} onOpenChange={(open) => !open && setConfirmingBack(false)}>
        <DialogContent>
          <DialogTitle>Turn back into page?</DialogTitle>
          <DialogDescription>
            The schema and views are removed. The rows stay as subpages.
          </DialogDescription>
          <div className="mt-4 flex justify-end gap-2">
            <Button variant="ghost" onClick={() => setConfirmingBack(false)}>
              Cancel
            </Button>
            <Button
              variant="danger"
              data-testid="confirm-turn-back"
              onClick={() =>
                turnBack.mutate(
                  { pageId: node.id },
                  {
                    onSuccess: () => setConfirmingBack(false),
                    onError: () => toast('Could not turn the page back'),
                  },
                )
              }
            >
              Turn back into page
            </Button>
          </div>
        </DialogContent>
      </Dialog>
      {isOpen && !isCollection && (
        <TreeBranch
          spaceId={spaceId}
          parentId={node.id}
          depth={depth + 1}
          expanded={expanded}
          onToggle={onToggle}
        />
      )}
    </li>
  )
})

/** TreeBranch renders the children of one expanded node. */
const TreeBranch = memo(function TreeBranch({
  spaceId,
  parentId,
  depth,
  expanded,
  onToggle,
}: {
  spaceId: string
  parentId: string
  depth: number
  expanded: Set<string>
  onToggle: (key: string) => void
}) {
  const { data, isError } = useChildren(spaceId, parentId)
  if (isError) return <p className="pl-6 text-sm text-text-muted">Could not load pages.</p>
  if (!data || data.length === 0) return null
  return (
    <ul role="group" className="flex flex-col">
      {data.map((node) => (
        <TreeNode
          key={node.id}
          spaceId={spaceId}
          node={node}
          depth={depth}
          expanded={expanded}
          onToggle={onToggle}
        />
      ))}
    </ul>
  )
})

/** onTreeKeyDown implements the arrow-key navigation of specs/frontend.md §7. */
export function onTreeKeyDown(event: React.KeyboardEvent) {
  const row = event.currentTarget as HTMLElement
  const items = Array.from(
    document.querySelectorAll<HTMLElement>('[role="treeitem"][data-page-id]'),
  )
  const index = items.indexOf(row)
  switch (event.key) {
    case 'ArrowDown':
      event.preventDefault()
      items[Math.min(index + 1, items.length - 1)]?.focus()
      break
    case 'ArrowUp':
      event.preventDefault()
      items[Math.max(index - 1, 0)]?.focus()
      break
    case 'ArrowRight':
      if (row.getAttribute('aria-expanded') === 'false') {
        event.preventDefault()
        row.querySelector<HTMLButtonElement>('button[aria-label="Expand"]')?.click()
      } else {
        items[Math.min(index + 1, items.length - 1)]?.focus()
      }
      break
    case 'ArrowLeft': {
      const expanded = row.getAttribute('aria-expanded')
      event.preventDefault()
      if (expanded === 'true') {
        row.querySelector<HTMLButtonElement>('button[aria-label="Collapse"]')?.click()
      } else {
        // Focus the parent row: the group list's containing li holds this
        // row's parent treeitem (document order puts it before the group).
        const group = row.parentElement?.closest('ul[role="group"]')
        const parentRow = group?.parentElement?.querySelector<HTMLElement>(
          '[role="treeitem"][data-page-id]',
        )
        ;(parentRow ?? row).focus()
      }
      break
    }
    case 'Home':
      event.preventDefault()
      items[0]?.focus()
      break
    case 'End':
      event.preventDefault()
      items[items.length - 1]?.focus()
      break
    case 'Enter': {
      const link = row.querySelector<HTMLAnchorElement>('a')
      if (link) link.click()
      break
    }
    default:
      break
  }
}

const STORAGE_KEY = 'thicket.tree.expanded'

/** loadExpanded reads the expanded set from localStorage. */
export function loadExpanded(): Set<string> {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY)
    if (!raw) return new Set()
    return new Set(JSON.parse(raw) as string[])
  } catch {
    return new Set()
  }
}

/** saveExpanded persists the expanded set to localStorage. */
export function saveExpanded(set: Set<string>) {
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify([...set]))
  } catch {
    // Storage full or blocked: expansion is a nicety, not data.
  }
}
