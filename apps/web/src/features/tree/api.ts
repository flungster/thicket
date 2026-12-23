import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

type PageSummary = components['schemas']['PageSummary']
type Page = components['schemas']['Page']

/** useChildren lists the direct children of one tree node (root when no parentId). */
export function useChildren(spaceId: string, parentId?: string) {
  return useQuery({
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
