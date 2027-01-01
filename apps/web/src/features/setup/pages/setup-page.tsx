import { useState, type FormEvent, type ReactNode } from 'react'
import { Navigate, useNavigate } from 'react-router'
import { ApiError } from '../../../api/client'
import { Skeleton } from '../../../components/ui/skeleton'
import { Button } from '../../../components/ui/button'
import { Input } from '../../../components/ui/input'
import { Label } from '../../../components/ui/label'
import { useSetup, useSetupStatus } from '../api'

/**
 * SetupPage: single-page wizard (FE§2) — workspace name, then the admin
 * account. Redirects to / once setup is already complete.
 */
export function SetupPage() {
  const { data: status, isPending } = useSetupStatus()
  const navigate = useNavigate()
  const [step, setStep] = useState<1 | 2>(1)
  const [workspaceName, setWorkspaceName] = useState('')
  const [email, setEmail] = useState('')
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const setup = useSetup()

  if (isPending) {
    return (
      <Centered>
        <Skeleton className="w-48" />
      </Centered>
    )
  }
  if (status && !status.required) {
    return <Navigate to="/" replace />
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    setError(null)
    setup.mutate(
      {
        workspaceName: workspaceName.trim(),
        email,
        username,
        displayName: displayName.trim(),
        password,
      },
      {
        onSuccess: () => navigate('/', { replace: true }),
        onError: (err) =>
          setError(
            err instanceof ApiError && err.code === 'SETUP_COMPLETE'
              ? 'Setup has already been completed.'
              : err instanceof ApiError && err.status === 400
                ? 'Some fields need attention.'
                : 'Something went wrong.',
          ),
      },
    )
  }

  return (
    <div className="flex h-screen flex-col items-center justify-center bg-bg">
      <h1 className="mb-6 text-xl font-semibold text-text">Set up Thicket</h1>
      {step === 1 ? (
        <form
          className="flex w-80 flex-col gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (workspaceName.trim()) setStep(2)
          }}
        >
          <div className="flex flex-col gap-1">
            <Label htmlFor="workspaceName">Workspace name</Label>
            <Input
              id="workspaceName"
              value={workspaceName}
              onChange={(e) => setWorkspaceName(e.target.value)}
              maxLength={100}
              autoFocus
            />
          </div>
          <Button type="submit" disabled={!workspaceName.trim()}>
            Continue
          </Button>
        </form>
      ) : (
        <form onSubmit={submit} className="flex w-80 flex-col gap-3">
          <div className="flex flex-col gap-1">
            <Label htmlFor="email">Email</Label>
            <Input
              id="email"
              type="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              maxLength={320}
              autoComplete="email"
              autoFocus
            />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="username">Username</Label>
            <Input
              id="username"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              pattern="[a-zA-Z0-9_.\-]{2,40}"
              maxLength={40}
              autoComplete="username"
            />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="displayName">Display name</Label>
            <Input
              id="displayName"
              value={displayName}
              onChange={(e) => setDisplayName(e.target.value)}
              maxLength={100}
            />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="setupPassword">Password</Label>
            <Input
              id="setupPassword"
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              minLength={10}
              maxLength={256}
              autoComplete="new-password"
            />
          </div>
          {error && <p className="text-sm text-danger">{error}</p>}
          <div className="flex gap-2">
            <Button type="button" variant="ghost" onClick={() => setStep(1)}>
              Back
            </Button>
            <Button
              type="submit"
              disabled={
                setup.isPending ||
                !email ||
                username.length < 2 ||
                !displayName.trim() ||
                password.length < 10
              }
            >
              {setup.isPending ? 'Setting up…' : 'Finish setup'}
            </Button>
          </div>
        </form>
      )}
    </div>
  )
}

function Centered({ children }: { children: ReactNode }) {
  return (
    <div className="flex h-screen items-center justify-center text-sm text-text-muted">
      {children}
    </div>
  )
}
