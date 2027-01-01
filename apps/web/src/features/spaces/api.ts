import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import { useMe } from '../auth/api'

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

/**
 * Whether the signed-in user may change pages of a space. Admins may edit
 * everything (API§1.6), whatever their membership says. While the space or
 * user profile is still loading, report false so a viewer never briefly sees
 * an editor.
 */
export function useCanEdit(spaceId: string | undefined) {
  const spaces = useSpaces()
  const me = useMe()
  const role = spaces.data?.find((space) => space.id === spaceId)?.myRole
  const isLoading = spaces.isLoading || me.isLoading
  return {
    isLoading,
    canEdit: !isLoading && (role !== 'VIEWER' || me.data?.role === 'ADMIN'),
  }
}

/** useSpaceBySlug resolves a slug from the space list. */
export function useSpaceBySlug(slug: string | undefined): Space | undefined {
  const { data } = useSpaces()
  return data?.find((space) => space.slug === slug)
}

/**
 * useSpaceRecent lists the space's recently updated pages with an excerpt
 * (FE§3.2): the API returns the newest three by default. Without a space
 * it asks for nothing.
 */
export function useSpaceRecent(spaceId: string | undefined) {
  return useQuery({
    queryKey: queryKeys.spaceRecent(spaceId!),
    enabled: Boolean(spaceId),
    queryFn: () =>
      unwrap(api.GET('/spaces/{spaceId}/recent', { params: { path: { spaceId: spaceId! } } })).then(
        (res) => res.items,
      ),
  })
}

type SpacePatchRequest = components['schemas']['SpacePatchRequest']

/** useSpaceMembers lists the users with a role in a space (API§2.3). */
export function useSpaceMembers(spaceId: string | undefined) {
  return useQuery({
    queryKey: queryKeys.spaceMembers(spaceId!),
    enabled: Boolean(spaceId),
    queryFn: () =>
      unwrap(
        api.GET('/spaces/{spaceId}/members', { params: { path: { spaceId: spaceId! } } }),
      ).then((res) => res.items),
  })
}

/** useMemberCandidates lists active users who can still join; owner/admin. */
export function useMemberCandidates(spaceId: string | undefined) {
  return useQuery({
    queryKey: queryKeys.spaceCandidates(spaceId!),
    enabled: Boolean(spaceId),
    queryFn: () =>
      unwrap(
        api.GET('/spaces/{spaceId}/member-candidates', {
          params: { path: { spaceId: spaceId! } },
        }),
      ).then((res) => res.items),
  })
}

/** useSpaceMemberUpsert adds a user to the space or changes a member's role. */
export function useSpaceMemberUpsert(spaceId: string | undefined) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ userId, role }: { userId: string; role: 'EDITOR' | 'VIEWER' }) =>
      unwrap(
        api.PUT('/spaces/{spaceId}/members/{userId}', {
          params: { path: { spaceId: spaceId!, userId } },
          body: { role },
        }),
      ),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.spaceMembers(spaceId!) })
      qc.invalidateQueries({ queryKey: queryKeys.spaceCandidates(spaceId!) })
      qc.invalidateQueries({ queryKey: queryKeys.spaces })
    },
  })
}

/** useSpaceMemberRemove removes one member from the space. */
export function useSpaceMemberRemove(spaceId: string | undefined) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (userId: string) =>
      unwrap(
        api.DELETE('/spaces/{spaceId}/members/{userId}', {
          params: { path: { spaceId: spaceId!, userId } },
        }),
      ),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.spaceMembers(spaceId!) })
      qc.invalidateQueries({ queryKey: queryKeys.spaceCandidates(spaceId!) })
      qc.invalidateQueries({ queryKey: queryKeys.spaces })
    },
  })
}

/** useUpdateSpace PATCHes a space's name, icon or visibility. */
export function useUpdateSpace() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, ...body }: { id: string } & SpacePatchRequest) =>
      unwrap(api.PATCH('/spaces/{spaceId}', { params: { path: { spaceId: id } }, body })),
    onSuccess: (space) => {
      qc.invalidateQueries({ queryKey: queryKeys.spaces })
      qc.invalidateQueries({ queryKey: queryKeys.space(space.slug) })
    },
  })
}
