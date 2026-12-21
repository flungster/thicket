import { useState, type FormEvent } from 'react'
import { ApiError } from '../../../api/client'
import { Button } from '../../../components/ui/button'
import { Input } from '../../../components/ui/input'
import { Label } from '../../../components/ui/label'
import { useToast } from '../../../components/ui/toast'
import { useChangePassword, useMe, useUpdateDisplayName } from '../api'

/** ProfilePage: display name and password change (specs/frontend.md §2). */
export function ProfilePage() {
  const { data: me } = useMe()
  if (!me) return null
  return (
    <div className="mx-auto flex max-w-xl flex-col gap-8 p-6">
      <h1 className="text-xl font-semibold text-text">Profile</h1>
      <NameSection currentName={me.displayName} />
      <PasswordSection />
    </div>
  )
}

function NameSection({ currentName }: { currentName: string }) {
  const [name, setName] = useState(currentName)
  const update = useUpdateDisplayName()
  const { toast } = useToast()

  function submit(e: FormEvent) {
    e.preventDefault()
    update.mutate(name.trim(), {
      onSuccess: () => toast('Name updated.'),
      onError: () => toast('Could not update your name.'),
    })
  }

  return (
    <form onSubmit={submit} className="flex flex-col gap-3">
      <h2 className="text-sm font-medium text-text">Name</h2>
      <div className="flex flex-col gap-1">
        <Label htmlFor="displayName">Display name</Label>
        <Input
          id="displayName"
          value={name}
          onChange={(e) => setName(e.target.value)}
          maxLength={100}
        />
      </div>
      <Button
        type="submit"
        disabled={update.isPending || name.trim() === '' || name.trim() === currentName}
      >
        Save
      </Button>
    </form>
  )
}

function PasswordSection() {
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const change = useChangePassword()
  const { toast } = useToast()

  function submit(e: FormEvent) {
    e.preventDefault()
    setError(null)
    change.mutate(
      { currentPassword, newPassword },
      {
        onSuccess: () => {
          setCurrentPassword('')
          setNewPassword('')
          toast('Password changed. Other sessions are signed out.')
        },
        onError: (err) =>
          setError(
            err instanceof ApiError && err.status === 401
              ? 'Your current password is incorrect.'
              : 'Something went wrong.',
          ),
      },
    )
  }

  return (
    <form onSubmit={submit} className="flex flex-col gap-3">
      <h2 className="text-sm font-medium text-text">Password</h2>
      <div className="flex flex-col gap-1">
        <Label htmlFor="currentPassword">Current password</Label>
        <Input
          id="currentPassword"
          type="password"
          value={currentPassword}
          onChange={(e) => setCurrentPassword(e.target.value)}
          autoComplete="current-password"
        />
      </div>
      <div className="flex flex-col gap-1">
        <Label htmlFor="newPassword">New password</Label>
        <Input
          id="newPassword"
          type="password"
          value={newPassword}
          onChange={(e) => setNewPassword(e.target.value)}
          autoComplete="new-password"
          minLength={10}
          maxLength={256}
        />
      </div>
      {error && <p className="text-sm text-danger">{error}</p>}
      <Button
        type="submit"
        disabled={change.isPending || currentPassword === '' || newPassword.length < 10}
      >
        Change password
      </Button>
    </form>
  )
}
