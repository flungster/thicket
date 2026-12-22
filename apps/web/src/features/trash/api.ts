import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

/** useTrash pages through the deleted pages, newest deletion first. */
export function useTrash() {
  return useInfiniteQuery({
    queryKey: queryKeys.trash,
    queryFn: ({ pageParam }) =>
      unwrap(api.GET('/trash', { params: { query: pageParam ? { cursor: pageParam } : {} } })),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor,
  })
}

/** useRestoreTrashed brings a page back from the trash. */
export function useRestoreTrashed() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (pageId: string) =>
      unwrap(api.POST('/trash/{pageId}/restore', { params: { path: { pageId } } })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: queryKeys.trash }),
  })
}

/** usePurgeTrashed deletes a trashed page forever. */
export function usePurgeTrashed() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (pageId: string) =>
      unwrap(api.DELETE('/trash/{pageId}', { params: { path: { pageId } } })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: queryKeys.trash }),
  })
}
