import { useState } from 'react'
import { ApiError } from '../../api/client'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { Skeleton } from '../../components/ui/skeleton'
import { Input } from '../../components/ui/input'
import { useToast } from '../../components/ui/toast'
import { SettingsLayout } from '../settings/settings-layout'
import { saveErrorMessage, useSettings, useUpdateSettings } from '../settings/api'
import {
  useInvites,
  usePatchUser,
  useResetUserPassword,
  useRevokeInvite,
  useUsers,
  type User,
} from './api'
import { InviteDialog } from './invite-dialog'

/**
 * UsersPage (/settings/users, API§2.8): the user list with role changes,
 * disable/enable and the admin password reset (shown once), the invite list
 * with revoking, and the auth settings (signup mode, session length).
 */
export function UsersPage() {
  const users = useUsers()
  const invites = useInvites()
  const patchUser = usePatchUser()
  const resetPassword = useResetUserPassword()
  const revokeInvite = useRevokeInvite()
  const { toast } = useToast()
  const [tempPassword, setTempPassword] = useState<{ user: string; password: string } | null>(null)

  function changeRole(user: User, role: 'ADMIN' | 'MEMBER') {
    patchUser.mutate(
      { userId: user.id, body: { role } },
      {
        onSuccess: () => toast('Role updated.'),
        onError: (err) => toast('Could not update role.', errorMessage(err)),
      },
    )
  }

  function toggleDisabled(user: User) {
    patchUser.mutate(
      { userId: user.id, body: { disabled: !user.disabled } },
      {
        onSuccess: () => toast(user.disabled ? 'User enabled.' : 'User disabled.'),
        onError: (err) => toast('Could not update user.', errorMessage(err)),
      },
    )
  }

  function reset(user: User) {
    resetPassword.mutate(user.id, {
      onSuccess: (res) =>
        setTempPassword({ user: user.displayName, password: res.temporaryPassword }),
      onError: (err) => toast('Could not reset password.', errorMessage(err)),
    })
  }

  return (
    <SettingsLayout>
      <div className="flex flex-col gap-8" data-testid="users-page">
        <section className="flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <h2 className="text-lg font-semibold text-text">Users</h2>
            <InviteDialog />
          </div>
          {users.isPending && <Skeleton />}
          {users.isError && <p className="text-sm text-danger">Could not load users.</p>}
          {users.data && (
            <table className="w-full text-sm" data-testid="user-table">
              <thead>
                <tr className="border-b border-border text-left text-text-muted">
                  <th className="py-2 font-medium">Name</th>
                  <th className="py-2 font-medium">Username</th>
                  <th className="py-2 font-medium">Role</th>
                  <th className="py-2 font-medium">Status</th>
                  <th className="py-2 font-medium" />
                </tr>
              </thead>
              <tbody>
                {users.data.items.map((user) => (
                  <tr
                    key={user.id}
                    className="border-b border-border/50"
                    data-testid={`user-${user.username}`}
                  >
                    <td className="py-2">{user.displayName}</td>
                    <td className="py-2 text-text-muted">{user.username}</td>
                    <td className="py-2">
                      <select
                        aria-label={`Role of ${user.username}`}
                        value={user.role}
                        disabled={patchUser.isPending}
                        onChange={(e) => changeRole(user, e.target.value as 'ADMIN' | 'MEMBER')}
                        className="rounded-control border border-border bg-bg px-2 py-1 text-sm"
                      >
                        <option value="ADMIN">Admin</option>
                        <option value="MEMBER">Member</option>
                      </select>
                    </td>
                    <td className="py-2">
                      {user.disabled ? (
                        <span className="text-text-muted">Disabled</span>
                      ) : (
                        <span className="text-text-muted">Active</span>
                      )}
                    </td>
                    <td className="py-2 text-right whitespace-nowrap">
                      <button
                        type="button"
                        className="mr-3 text-text-muted hover:text-text"
                        onClick={() => toggleDisabled(user)}
                        disabled={patchUser.isPending}
                      >
                        {user.disabled ? 'Enable' : 'Disable'}
                      </button>
                      <button
                        type="button"
                        className="text-text-muted hover:text-text"
                        onClick={() => reset(user)}
                        disabled={resetPassword.isPending}
                      >
                        Reset password
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>

        <section className="flex flex-col gap-3">
          <h2 className="text-lg font-semibold text-text">Invites</h2>
          {invites.data && invites.data.items.length === 0 && (
            <p className="text-sm text-text-muted">No live invites.</p>
          )}
          <ul className="flex flex-col gap-2">
            {invites.data?.items.map((invite) => (
              <li
                key={invite.id}
                className="flex items-center justify-between gap-3 text-sm"
                data-testid={`invite-${invite.id}`}
              >
                <span>
                  {invite.role === 'ADMIN' ? 'Admin' : 'Member'}
                  {invite.email ? ` · ${invite.email}` : ''} · expires{' '}
                  {new Date(invite.expiresAt).toLocaleDateString()}
                </span>
                <button
                  type="button"
                  className="text-text-muted hover:text-text"
                  onClick={() =>
                    revokeInvite.mutate(invite.id, {
                      onSuccess: () => toast('Invite revoked.'),
                      onError: () => toast('Could not revoke invite.'),
                    })
                  }
                >
                  Revoke
                </button>
              </li>
            ))}
          </ul>
        </section>

        <AuthSettings />

        {tempPassword && (
          <Dialog open onOpenChange={(open) => !open && setTempPassword(null)}>
            <DialogContent>
              <DialogTitle className="text-base font-semibold">Temporary password</DialogTitle>
              <DialogDescription className="mt-1 text-sm text-text-muted">
                Shown once. Give this to {tempPassword.user} now; it cannot be seen again.
              </DialogDescription>
              <code
                className="mt-3 block rounded-control border border-border bg-bg-hover px-3 py-2 text-sm break-all"
                data-testid="temporary-password"
              >
                {tempPassword.password}
              </code>
              <div className="mt-4 flex justify-end">
                <Button type="button" variant="primary" onClick={() => setTempPassword(null)}>
                  Done
                </Button>
              </div>
            </DialogContent>
          </Dialog>
        )}
      </div>
    </SettingsLayout>
  )
}

// AuthSettings edits auth.signup_mode and auth.session_days with the shared
// settings hooks (CFG§2).
function AuthSettings() {
  const settings = useSettings()
  const update = useUpdateSettings()
  const [mode, setMode] = useState<string | null>(null)
  const [days, setDays] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  const currentMode = String(settings.data?.['auth.signup_mode'] ?? 'INVITE_ONLY')
  const currentDays = String(settings.data?.['auth.session_days'] ?? '30')
  const modeValue = mode ?? currentMode
  const daysValue = days ?? currentDays
  const dirty = modeValue !== currentMode || daysValue !== currentDays

  function save() {
    setError(null)
    const values: Record<string, unknown> = {}
    if (modeValue !== currentMode) values['auth.signup_mode'] = modeValue
    if (daysValue !== currentDays) values['auth.session_days'] = Number(daysValue)
    if (Object.keys(values).length === 0) return
    update.mutate(values, {
      onSuccess: () => {
        setMode(null)
        setDays(null)
      },
      onError: (err) => setError(saveErrorMessage(err)),
    })
  }

  if (!settings.data) return null
  return (
    <section className="flex flex-col gap-3" data-testid="auth-settings">
      <h2 className="text-lg font-semibold text-text">Sign-up and sessions</h2>
      <div className="flex flex-col gap-1">
        <label className="text-sm" htmlFor="signup-mode">
          Sign-up mode
        </label>
        <select
          id="signup-mode"
          value={modeValue}
          onChange={(e) => setMode(e.target.value)}
          className="w-48 rounded-control border border-border bg-bg px-2 py-1 text-sm"
        >
          <option value="INVITE_ONLY">Invite only</option>
          <option value="OPEN">Open</option>
          <option value="DISABLED">Disabled</option>
        </select>
        <p className="text-xs text-text-muted">
          Invite only requires a valid invite link; open lets anyone sign up.
        </p>
      </div>
      <div className="flex flex-col gap-1">
        <label className="text-sm" htmlFor="session-days">
          Session length (days)
        </label>
        <Input
          id="session-days"
          type="number"
          min={1}
          max={365}
          value={daysValue}
          onChange={(e) => setDays(e.target.value)}
          className="max-w-40"
        />
        <p className="text-xs text-text-muted">
          Signed-in sessions end after this many days without use.
        </p>
      </div>
      {error && <p className="text-sm text-danger">{error}</p>}
      <Button
        type="button"
        className="self-start"
        disabled={update.isPending || !dirty}
        onClick={save}
      >
        Save
      </Button>
    </section>
  )
}

function errorMessage(err: unknown): string | undefined {
  if (!(err instanceof ApiError)) return undefined
  const fields = err.details?.fields as Record<string, string> | undefined
  return fields ? Object.values(fields).join('. ') : err.message
}
