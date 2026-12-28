import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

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

/** useDeletePage soft-deletes a page (with its subtree) and refreshes trees. */
export function useDeletePage() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) =>
      unwrap(api.DELETE('/pages/{pageId}', { params: { path: { pageId: id } } })).then(
        () => undefined as Page | undefined,
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.spaces }),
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
    onSettled: (_page, _error, vars) => {
      // The breadcrumbs and version of an open page screen.
      void qc.invalidateQueries({ queryKey: queryKeys.page(vars.id) })
      void qc.invalidateQueries({ queryKey: queryKeys.spaces })
    },
  })
}
