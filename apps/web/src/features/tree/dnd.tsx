import {
  DndContext,
  PointerSensor,
  pointerWithin,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import type { ReactNode } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

type PageMoveRequest = components['schemas']['PageMoveRequest']
type PageSummary = components['schemas']['PageSummary']

/** Where the pointer sits inside the hovered row (specs/frontend.md §3). */
export type DropZone = 'before' | 'inside' | 'after'

/**
 * Splits a row into thirds (FE§3): top = insert before the row, middle =
 * become a child of it, bottom = insert after.
 */
export function zoneAt(y: number, rect: { top: number; height: number }): DropZone {
  const third = (y - rect.top) / rect.height
  if (third < 1 / 3) return 'before'
  if (third > 2 / 3) return 'after'
  return 'inside'
}

/**
 * useTreeDrop turns a finished drag into a /move request. The zone comes from
 * the dragged row's translated center over the target row; the parent
 * context travels in the draggable/droppable data registered on each row.
 */
export function useTreeDrop(spaceId: string) {
  const movePage = useMovePage()
  return (event: DragEndEvent) => {
    const over = event.over
    if (!over) return
    const translated = event.active.rect.current.translated
    const y = translated
      ? translated.top + translated.height / 2
      : over.rect.top + over.rect.height / 2
    const zone = zoneAt(y, over.rect)
    const targetId = String(over.id)
    const fromParentId = (event.active.data.current?.parentId as string | null | undefined) ?? null
    const targetParentId = (over.data.current?.parentId as string | null | undefined) ?? null

    let body: PageMoveRequest
    let toParentId: string | undefined = fromParentId ?? undefined
    if (zone === 'inside') {
      body = { parentId: targetId }
      toParentId = targetId
    } else {
      const anchor = zone === 'before' ? 'beforeId' : 'afterId'
      if (targetParentId !== fromParentId) {
        // Different parents: name the destination explicitly (null = root).
        body = { parentId: targetParentId, [anchor]: targetId } as PageMoveRequest
        toParentId = targetParentId ?? undefined
      } else {
        // Same parent: omitting parentId keeps the current one.
        body = { [anchor]: targetId } as PageMoveRequest
      }
    }
    movePage.mutate({
      id: String(event.active.id),
      spaceId,
      fromParentId: fromParentId ?? undefined,
      toParentId,
      body,
    })
  }
}

const preventClick = (event: MouseEvent) => event.preventDefault()

// Releasing a drag clicks the dragged row's link. The sensor stops that click
// before the router sees it, so without this the browser follows the link with a
// full page load, which also cancels the move request. Window capture runs
// before the sensor's document listener.
function blockClickAfterDrag() {
  window.addEventListener('click', preventClick, true)
}

function releaseClick() {
  // The click fires right after the drop, so release on the next task.
  setTimeout(() => window.removeEventListener('click', preventClick, true))
}

/**
 * TreeDndContext wraps the page tree with the drag machinery. A small
 * activation distance keeps plain clicks working on rows and links.
 */
export function TreeDndContext({
  onDrop,
  children,
}: {
  onDrop: (event: DragEndEvent) => void
  children: ReactNode
}) {
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }))
  return (
    <DndContext
      sensors={sensors}
      collisionDetection={pointerWithin}
      onDragStart={blockClickAfterDrag}
      onDragCancel={releaseClick}
      onDragEnd={(event) => {
        releaseClick()
        if (event.over && String(event.over.id) !== String(event.active.id)) {
          onDrop(event)
        }
      }}
    >
      {children}
    </DndContext>
  )
}

/** Move vars: the request body plus the cache context for the optimistic update. */
export interface MovePageVars {
  id: string
  spaceId: string
  /** Current parent of the dragged page; undefined = the space root. */
  fromParentId?: string
  /** Destination parent after the move; undefined = unchanged. */
  toParentId?: string
  body: PageMoveRequest
}

type ChildrenList = PageSummary[]

/**
 * useMovePage moves a page and rewrites the affected tree caches before the
 * server answers, restoring the snapshot when the move fails (FE§3).
 */
export function useMovePage() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, body }: MovePageVars) =>
      unwrap(
        api.POST('/pages/{pageId}/move', {
          params: { path: { pageId: id } },
          body,
        }),
      ),
    onMutate: async (vars) => {
      await qc.cancelQueries({ queryKey: queryKeys.spaces })
      const fromKey = queryKeys.treeChildren(vars.spaceId, vars.fromParentId)
      const toKey = queryKeys.treeChildren(vars.spaceId, vars.toParentId)
      const snapshotFrom = qc.getQueryData<ChildrenList>(fromKey)
      const snapshotTo = qc.getQueryData<ChildrenList>(toKey)

      qc.setQueryData<ChildrenList>(fromKey, (list) => list?.filter((page) => page.id !== vars.id))
      const moved = snapshotFrom?.find((page) => page.id === vars.id)
      if (moved) {
        const dest: PageSummary = { ...moved, parentId: vars.body.parentId ?? null }
        qc.setQueryData<ChildrenList>(toKey, (list) => {
          const next = [...(list ?? [])]
          const anchor = vars.body.beforeId ?? vars.body.afterId
          const index = anchor ? next.findIndex((page) => page.id === anchor) : -1
          if (index === -1) next.push(dest)
          else if (vars.body.afterId) next.splice(index + 1, 0, dest)
          else next.splice(index, 0, dest)
          return next
        })
      }
      return { fromKey, toKey, snapshotFrom, snapshotTo }
    },
    onError: (_error, _vars, context) => {
      if (!context) return
      qc.setQueryData(context.fromKey, context.snapshotFrom)
      qc.setQueryData(context.toKey, context.snapshotTo)
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.spaces })
    },
  })
}
