import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import { useToast } from '../../components/ui/toast'

type PageSummary = components['schemas']['PageSummary']
type Page = components['schemas']['Page']
type PageMoveRequest = components['schemas']['PageMoveRequest']

/** useChildren lists the direct children of one tree node (root when no parentId). */
export function useChildren(spaceId: string, parentId?: string, enabled = true) {
  return useQuery({
    enabled,
    queryKey: queryKeys.treeChildren(spaceId, parentId),
    queryFn: () =>
      unwrap(
        api.GET('/spaces/{spaceId}/tree', {
          params: {
            path: { spaceId },
            query: parentId ? { parentId } : {},
          },
        }),
      ).then((res) => res.items as PageSummary[]),
  })
}

/** useCreatePage POSTs a page and refreshes the space's tree caches. */
export function useCreatePage() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: components['schemas']['PageCreateRequest']) =>
      unwrap(api.POST('/pages', { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.spaces }),
  })
}

/**
 * useRenamePage renames a page through the versioned PUT: it needs the
 * current representation and If-Match (specs/api.md §1.4), so it GETs the
 * page first. Renaming only touches title; the rest rides along unchanged.
 */
export function useRenamePage() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, title }: { id: string; title: string }) => {
      const page = await unwrap(api.GET('/pages/{pageId}', { params: { path: { pageId: id } } }))
      return unwrap(
        api.PUT('/pages/{pageId}', {
          params: { path: { pageId: id }, header: { 'If-Match': `"${page.version}"` } },
          body: {
            title,
            icon: page.icon ?? undefined,
            frontmatterRaw: page.frontmatterRaw ?? '',
            contentMd: page.contentMd,
          } satisfies components['schemas']['PageUpdateRequest'],
        }),
      )
    },
    onSuccess: (saved) => {
      // An open page screen takes the new title and version from here.
      qc.setQueryData(queryKeys.page(saved.id), saved)
      return qc.invalidateQueries({ queryKey: queryKeys.spaces })
    },
  })
}

/**
 * undoMoveBody is the /move request that puts a page back where it was
 * (FE§8.5): after its old previous neighbour, or before its old next one when
 * it sat first. The neighbour list is the old parent's children.
 */
export function undoMoveBody(
  list: Pick<PageSummary, 'id'>[] | undefined,
  id: string,
  parentId: string | null,
  spaceId?: string,
): PageMoveRequest {
  const index = list?.findIndex((page) => page.id === id) ?? -1
  const prev = index > 0 ? list?.[index - 1] : undefined
  const next = index >= 0 ? list?.[index + 1] : undefined
  return {
    parentId,
    ...(prev ? { afterId: prev.id } : next ? { beforeId: next.id } : {}),
    // A root move into another space needs its destination named.
    ...(parentId === null && spaceId ? { spaceId } : {}),
  }
}

/** useDeletePage soft-deletes a page (with its subtree), refreshes trees, and
 * offers Undo through the trash (FE§8.5). */
export function useDeletePage() {
  const qc = useQueryClient()
  const { toast } = useToast()
  return useMutation({
    mutationFn: (id: string) =>
      unwrap(api.DELETE('/pages/{pageId}', { params: { path: { pageId: id } } })).then(
        () => undefined as Page | undefined,
      ),
    onSuccess: (_result, id) => {
      void qc.invalidateQueries({ queryKey: queryKeys.spaces })
      void qc.invalidateQueries({ queryKey: queryKeys.trash })
      toast('Page deleted', undefined, {
        label: 'Undo',
        onAction: () => {
          void unwrap(api.POST('/trash/{pageId}/restore', { params: { path: { pageId: id } } }))
            .then(() => {
              void qc.invalidateQueries({ queryKey: queryKeys.spaces })
              void qc.invalidateQueries({ queryKey: queryKeys.trash })
            })
            .catch(() => toast('Could not restore page'))
        },
      })
    },
  })
}

/**
 * useDuplicatePage copies a page and its subtree (FE§8.5): the copy appears
 * after the original in the tree; nothing else opens.
 */
export function useDuplicatePage() {
  const qc = useQueryClient()
  const { toast } = useToast()
  return useMutation({
    mutationFn: (id: string) =>
      unwrap(api.POST('/pages/{pageId}/duplicate', { params: { path: { pageId: id } } })),
    onSuccess: (copy) => {
      void qc.invalidateQueries({ queryKey: queryKeys.spaces })
      toast('Page duplicated', copy.title)
    },
    onError: () => toast('Could not duplicate page'),
  })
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
  const { toast } = useToast()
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
      let snapshotFrom = qc.getQueryData<ChildrenList>(fromKey)
      // Undo needs the old neighbours (R9-F19): when that list was never cached
      // — a Move to from outside the tree, e.g. the TopBar dialog — fetch it
      // now so Undo knows exactly where to put the page back.
      if (snapshotFrom === undefined) {
        snapshotFrom = await unwrap(
          api.GET('/spaces/{spaceId}/tree', {
            params: {
              path: { spaceId: vars.spaceId },
              query: vars.fromParentId ? { parentId: vars.fromParentId } : {},
            },
          }),
        ).then((res) => res.items as ChildrenList)
      }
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
    onSuccess: (_page, vars, context) => {
      if (!context) return
      // FE§8.5: the toast's Undo puts the page back beside its old neighbour,
      // under its old parent. The body's parentId is the destination of this
      // move (R9-F04), so it must not be used here.
      const undo = undoMoveBody(
        context.snapshotFrom,
        vars.id,
        vars.fromParentId ?? null,
        vars.spaceId,
      )
      toast('Page moved', undefined, {
        label: 'Undo',
        onAction: () => {
          void unwrap(
            api.POST('/pages/{pageId}/move', { params: { path: { pageId: vars.id } }, body: undo }),
          )
            .then(() => qc.invalidateQueries({ queryKey: queryKeys.spaces }))
            .catch(() => toast('Could not move page back'))
        },
      })
    },
    onSettled: (_page, _error, vars) => {
      // The breadcrumbs and version of an open page screen.
      void qc.invalidateQueries({ queryKey: queryKeys.page(vars.id) })
      void qc.invalidateQueries({ queryKey: queryKeys.spaces })
    },
  })
}
