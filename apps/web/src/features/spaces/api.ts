import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

type Space = components['schemas']['Space']
type SpaceCreateRequest = components['schemas']['SpaceCreateRequest']

/** useSpaces lists the spaces visible to the signed-in user. */
export function useSpaces() {
  return useQuery({
    queryKey: queryKeys.spaces,
    queryFn: () => unwrap(api.GET('/spaces')).then((res) => res.items),
  })
}

/** useCreateSpace POSTs a space and refreshes the list. */
export function useCreateSpace() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: SpaceCreateRequest) => unwrap(api.POST('/spaces', { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.spaces }),
  })
}

/** useRenameSpace PATCHes a space's name. */
export function useRenameSpace() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, name }: { id: string; name: string }) =>
      unwrap(
        api.PATCH('/spaces/{spaceId}', {
          params: { path: { spaceId: id } },
          body: { name },
        }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.spaces }),
  })
}

/** useSpaceBySlug resolves a slug from the space list. */
export function useSpaceBySlug(slug: string | undefined): Space | undefined {
  const { data } = useSpaces()
  return data?.find((space) => space.slug === slug)
}
