import { useInfiniteQuery, useMutation, useQuery } from '@tanstack/react-query'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

export interface RevisionSummary {
  id: string
  pageVersion: number
  title: string
  author: { id: string; displayName: string } | null
  createdAt: string
}

export interface Revision extends RevisionSummary {
  frontmatterRaw: string
  contentMd: string
}

/** useRevisions lists a page's revisions, newest first, while `enabled`. */
export function useRevisions(pageId: string, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: queryKeys.revisions(pageId),
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/pages/{pageId}/revisions', {
          params: { path: { pageId }, query: pageParam ? { cursor: pageParam } : {} },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    enabled,
  })
}

/** useRevision loads one revision; idle until an id is given. */
export function useRevision(pageId: string, revisionId: string | null) {
  return useQuery({
    queryKey: queryKeys.revision(pageId, revisionId ?? ''),
    queryFn: (): Promise<Revision> =>
      unwrap(
        api.GET('/pages/{pageId}/revisions/{revisionId}', {
          params: { path: { pageId, revisionId: revisionId ?? '' } },
        }),
      ),
    enabled: revisionId !== null,
  })
}

/** useRestoreRevision restores a revision as a normal versioned save. */
export function useRestoreRevision(pageId: string) {
  return useMutation({
    mutationFn: ({ revisionId, version }: { revisionId: string; version: number }) =>
      unwrap(
        api.POST('/pages/{pageId}/revisions/{revisionId}/restore', {
          params: { path: { pageId, revisionId }, header: { 'If-Match': `"${version}"` } },
        }),
      ),
  })
}
