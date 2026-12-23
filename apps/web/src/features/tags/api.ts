import { useInfiniteQuery } from '@tanstack/react-query'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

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
