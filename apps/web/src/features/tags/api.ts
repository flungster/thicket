import { useInfiniteQuery, useMutation, useQuery } from '@tanstack/react-query'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import type { components } from '../../api/schema'

type Tag = components['schemas']['Tag']
type JobAccepted = components['schemas']['JobAccepted']

/** useTags lists every tag with its page count (API§2.6). */
export function useTags() {
  return useQuery({
    queryKey: queryKeys.tags,
    queryFn: () => unwrap(api.GET('/tags')).then((res) => res.items),
  })
}

/** useTagPages lists the pages carrying a tag, cursor by cursor (API§1.3). */
export function useTagPages(name: string) {
  return useInfiniteQuery({
    queryKey: queryKeys.tagPages(name),
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/tags/{name}/pages', {
          params: { path: { name }, query: pageParam ? { cursor: pageParam } : {} },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor,
  })
}

// --- Tag management (API§2.6, V1.2-T14): admin-only; each action returns
// the 202 job to poll with useJob, and the settings page refreshes the
// list once the job finishes. A 409 (rename onto an existing tag) throws
// the server's message as an ApiError. ---

/** useRenameTag renames a tag; the TAG_CHANGE job rewrites the pages. */
export function useRenameTag() {
  return useMutation({
    mutationFn: (body: { name: string; to: string }) =>
      unwrap<JobAccepted>(api.POST('/tags/rename', { body })),
  })
}

/** useMergeTags merges a tag into another. */
export function useMergeTags() {
  return useMutation({
    mutationFn: (body: { name: string; into: string }) =>
      unwrap<JobAccepted>(api.POST('/tags/merge', { body })),
  })
}

/** useDeleteTag removes a tag from every page. */
export function useDeleteTag() {
  return useMutation({
    mutationFn: (body: { name: string }) => unwrap<JobAccepted>(api.POST('/tags/delete', { body })),
  })
}

export type { Tag }
