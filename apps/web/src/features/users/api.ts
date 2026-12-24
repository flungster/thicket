import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

/**
 * Users administration hooks (M4-T01, API§2.8): the user list, patch, admin
 * password reset, invites and the public signup calls.
 */

export type User = components['schemas']['User']
export type UserPatchRequest = components['schemas']['UserPatchRequest']

/** useUsers loads the paginated user list (single page for a homelab). */
export function useUsers() {
  return useQuery({
    queryKey: queryKeys.users,
    queryFn: () => unwrap<components['schemas']['UserList']>(api.GET('/users')),
  })
}

/** usePatchUser changes role, disabled state or display name. */
export function usePatchUser() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ userId, body }: { userId: string; body: UserPatchRequest }) =>
      unwrap<User>(api.PATCH('/users/{userId}', { params: { path: { userId } }, body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.users }),
  })
}

/** useResetUserPassword sets a temporary password; shown once. */
export function useResetUserPassword() {
  return useMutation({
    mutationFn: (userId: string) =>
      unwrap<components['schemas']['PasswordResetResponse']>(
        api.POST('/users/{userId}/password-reset', { params: { path: { userId } } }),
      ),
  })
}

export function useInvites() {
  return useQuery({
    queryKey: queryKeys.invites,
    queryFn: () => unwrap<components['schemas']['InviteList']>(api.GET('/invites')),
  })
}

/** useCreateInvite mints an invite; the link is returned once. */
export function useCreateInvite() {
  const qc = useQueryClient()
  return useMutation({
    // expiresInDays defaults to 7 (API§2.8); the type marks it required
    // because the schema carries a default.
    mutationFn: (body: { role: 'ADMIN' | 'MEMBER'; email?: string }) =>
      unwrap<components['schemas']['InviteCreated']>(
        api.POST('/invites', { body: { ...body, expiresInDays: 7 } }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.invites }),
  })
}

/** useRevokeInvite soft-deletes an invite. */
export function useRevokeInvite() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (inviteId: string) =>
      unwrap(api.DELETE('/invites/{inviteId}', { params: { path: { inviteId } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.invites }),
  })
}
