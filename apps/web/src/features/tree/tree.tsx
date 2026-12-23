import { useChildren, useCreatePage, useDeletePage, useRenamePage } from './api'
import { TreeDndContext, useTreeDrop } from './dnd'
import { MoveDialog } from './move-dialog'
import { useDraggable, useDroppable } from '@dnd-kit/core'
import { cn } from '../../lib/cn'
import type { components } from '../../api/schema'
import { useToast } from '../../components/ui/toast'
import { Input } from '../../components/ui/input'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu'
import { useRef, useState } from 'react'
import { Link } from 'react-router'

type PageSummary = components['schemas']['PageSummary']

/**
 * The page tree of one space. Rows lazy-load their children on expand and
 * support keyboard navigation per specs/frontend.md §7: arrow keys move
 * and fold, Enter opens.
 */
export function SpaceTree({ spaceId }: { spaceId: string }) {
  const [expanded, setExpanded] = useState<Set<string>>(loadExpanded)

  const toggle = (key: string) => {
    setExpanded((prev) => {
      const next = new Set(prev)
      if (next.has(key)) next.delete(key)
      else next.add(key)
      saveExpanded(next)
      return next
    })
  }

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

function TreeNode({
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

  // The row is both draggable and a drop target for reordering/re-parenting.
  const { listeners, setNodeRef, transform, isDragging } = useDraggable({
    id: node.id,
    data: { parentId: node.parentId ?? null },
  })
  const { setNodeRef: setDropRef, isOver } = useDroppable({
    id: node.id,
    data: { parentId: node.parentId ?? null },
  })

  return (
    <li role="none">
      <div
        ref={(el) => {
          setNodeRef(el)
          setDropRef(el)
        }}
        role="treeitem"
        aria-expanded={node.hasChildren || isOpen ? isOpen : undefined}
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
        {node.hasChildren ? (
          <button
            type="button"
            className="w-4 text-center text-text-muted"
            aria-label={isOpen ? 'Collapse' : 'Expand'}
            onClick={() => onToggle(node.id)}
          >
            {isOpen ? '▾' : '▸'}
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
          <Link to={`/p/${node.id}`} className="flex-1 truncate">
            {node.icon ? `${node.icon} ` : ''}
            {node.title || 'Untitled'}
          </Link>
        )}
        <span className="hidden gap-0.5 group-focus-within:flex group-hover:flex has-[[data-state=open]]:flex">
          <button
            type="button"
            className="rounded px-1 text-text-muted hover:text-text"
            aria-label={`New page under ${node.title || 'Untitled'}`}
            onClick={addChild}
          >
            +
          </button>
          <PageMenu
            node={node}
            onRename={() => {
              setDraft(node.title)
              setRenaming(true)
            }}
          />
        </span>
      </div>
      {isOpen && (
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
}

/** TreeBranch renders the children of one expanded node. */
function TreeBranch({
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
}

/** PageMenu is the row's ⋯ menu: rename (inline, via onRename) and delete. */
function PageMenu({ node, onRename }: { node: PageSummary; onRename: () => void }) {
  const deletePage = useDeletePage()
  const { toast } = useToast()
  const renameChosen = useRef(false)
  const [moving, setMoving] = useState(false)

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        className="rounded px-1 text-text-muted hover:text-text"
        aria-label={`Actions for ${node.title || 'Untitled'}`}
      >
        ⋯
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="end"
        // The field is shown once the menu has let go of focus, which would
        // otherwise go back to ⋯ and close it again.
        onCloseAutoFocus={(event) => {
          if (!renameChosen.current) return
          renameChosen.current = false
          event.preventDefault()
          onRename()
        }}
      >
        <DropdownMenuItem onSelect={() => (renameChosen.current = true)}>Rename</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => setMoving(true)}>Move to</DropdownMenuItem>
        <DropdownMenuItem
          className="text-danger"
          onSelect={() =>
            deletePage.mutate(node.id, {
              onError: () => toast('Could not delete page'),
            })
          }
        >
          Delete
        </DropdownMenuItem>
      </DropdownMenuContent>
      {moving && <MoveDialog node={node} onClose={() => setMoving(false)} />}
    </DropdownMenu>
  )
}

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
        // row's parent treeitem.
        const group = row.parentElement?.closest('ul[role="group"]')
        const parentRow = group?.parentElement?.querySelector<HTMLElement>(
          ':scope > [role="treeitem"]',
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
