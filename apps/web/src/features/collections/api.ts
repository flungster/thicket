import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import { createPage } from '../pages/api'

type CollectionView = components['schemas']['CollectionView']
type ViewCreate = components['schemas']['CollectionViewCreateRequest']

/** useCollectionViews lists a collection's saved views in tab order. */
export function useCollectionViews(pageId: string | undefined) {
  return useQuery({
    queryKey: queryKeys.collectionViews(pageId ?? ''),
    enabled: pageId !== undefined,
    queryFn: () =>
      unwrap(
        api.GET('/collections/{pageId}/views', {
          params: { path: { pageId: pageId as string } },
        }),
      ).then((res) => res.items as CollectionView[]),
  })
}

/** useCreateView adds a view last in the tab order; the type is fixed here. */
export function useCreateView(pageId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: ViewCreate) =>
      unwrap(api.POST('/collections/{pageId}/views', { params: { path: { pageId } }, body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) }),
  })
}

/** useRenameView renames a view under If-Match (views carry a version). */
export function useRenameView(pageId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ view, name }: { view: CollectionView; name: string }) =>
      unwrap(
        api.PUT('/views/{viewId}', {
          params: {
            path: { viewId: view.id },
            header: { 'If-Match': `"${view.version}"` },
          },
          body: { name },
        }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) }),
  })
}

/** useDeleteView removes a view; the server refuses the last one. */
export function useDeleteView(pageId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (viewId: string) =>
      unwrap(api.DELETE('/views/{viewId}', { params: { path: { viewId } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) }),
  })
}

/**
 * useConvertToCollection turns a page into a collection; the server creates
 * the empty schema and the default "All" table view.
 */
export function useConvertToCollection() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ pageId }: { pageId: string }) =>
      unwrap(api.POST('/pages/{pageId}/collection', { params: { path: { pageId } } })),
    onSuccess: (_result, { pageId }) => {
      void qc.invalidateQueries({ queryKey: queryKeys.page(pageId) })
      void qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) })
      void qc.invalidateQueries({ queryKey: queryKeys.spaces })
    },
  })
}

/**
 * useTurnBackIntoPage turns a collection back into a page: the schema and
 * views go, the rows stay as ordinary subpages.
 */
export function useTurnBackIntoPage() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ pageId }: { pageId: string }) =>
      unwrap(api.DELETE('/pages/{pageId}/collection', { params: { path: { pageId } } })),
    onSuccess: (_result, { pageId }) => {
      void qc.invalidateQueries({ queryKey: queryKeys.page(pageId) })
      void qc.removeQueries({ queryKey: queryKeys.collectionViews(pageId) })
      void qc.invalidateQueries({ queryKey: queryKeys.spaces })
    },
  })
}

/**
 * useCreateCollection is the sidebar's "New collection": a page created and
 * converted in one go, so the leaf appears as a collection right away.
 */
export function useCreateCollection() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ spaceId, parentId }: { spaceId: string; parentId?: string }) => {
      const page = await createPage({ spaceId, parentId: parentId ?? null, title: 'Untitled' })
      return unwrap(
        api.POST('/pages/{pageId}/collection', { params: { path: { pageId: page.id } } }),
      )
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.spaces }),
  })
}
