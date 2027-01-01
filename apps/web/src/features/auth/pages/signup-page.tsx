import { useState, type FormEvent } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { ApiError } from '../../../api/client'
import { Skeleton } from '../../../components/ui/skeleton'
import { Button } from '../../../components/ui/button'
import { Input } from '../../../components/ui/input'
import { Label } from '../../../components/ui/label'
import { useSignup, useSignupInfo } from '../api'

/**
 * SignupPage (/signup?invite=): the public signup screen. It reads the mode
 * and the invite validity from /auth/signup-info; a signup-mode of DISABLED
 * or an unusable invite shows one generic message for every bad-invite case
 * (API§2.8, Q-021 #11).
 */
export function SignupPage() {
  const [searchParams] = useSearchParams()
  const invite = searchParams.get('invite') ?? ''
  const navigate = useNavigate()
  const info = useSignupInfo(invite)

  const [email, setEmail] = useState('')
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const signup = useSignup()

  // An email-restricted invite prefills its address (API§2.8).
  const [prefilled, setPrefilled] = useState(false)
  if (!prefilled && info.data?.email && !email) {
    setPrefilled(true)
    setEmail(info.data.email)
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    setError(null)
    signup.mutate(
      {
        email,
        username,
        displayName,
        password,
        ...(invite ? { invite } : {}),
      },
      {
        onSuccess: () => navigate('/', { replace: true }),
        onError: (err) =>
          setError(
            err instanceof ApiError && err.status === 429
              ? 'Too many attempts. Try again later.'
              : 'Something went wrong.',
          ),
      },
    )
  }

  // The form only makes sense when signup can succeed: any mode but
  // DISABLED, and an invite (if the mode requires one) must be valid.
  const formAllowed =
    !!info.data &&
    info.data.mode !== 'DISABLED' &&
    !(info.data.mode === 'INVITE_ONLY' && (!invite || !info.data.inviteValid)) &&
    !(invite && !info.data.inviteValid)

  return (
    <div className="flex h-screen flex-col items-center justify-center gap-6 bg-bg">
      <h1 className="text-xl font-semibold text-text">Sign up for Thicket</h1>
      {info.isPending && <Skeleton />}
      {info.isError && <p className="text-sm text-danger">Something went wrong.</p>}
      {info.data?.mode === 'DISABLED' && (
        <p className="text-sm text-text-muted" data-testid="signup-disabled">
          Sign-up is disabled on this workspace.
        </p>
      )}
      {info.data?.mode !== 'DISABLED' && info.data && invite && !info.data.inviteValid && (
        <p className="text-sm text-danger" data-testid="signup-invite-invalid">
          This invite link is not valid.
        </p>
      )}
      {info.data?.mode === 'INVITE_ONLY' && !invite && (
        <p className="text-sm text-text-muted" data-testid="signup-invite-required">
          Sign-up needs an invite link.
        </p>
      )}
      {formAllowed && (
        <form onSubmit={submit} className="flex w-80 flex-col gap-3" data-testid="signup-form">
          <div className="flex flex-col gap-1">
            <Label htmlFor="email">Email</Label>
            <Input
              id="email"
              type="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              autoComplete="email"
            />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="username">Username</Label>
            <Input
              id="username"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              autoComplete="username"
              minLength={2}
              maxLength={40}
            />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="displayName">Display name</Label>
            <Input
              id="displayName"
              value={displayName}
              onChange={(e) => setDisplayName(e.target.value)}
              autoComplete="name"
              maxLength={100}
            />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="password">Password</Label>
            <Input
              id="password"
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              autoComplete="new-password"
              minLength={10}
            />
          </div>
          {error && <p className="text-sm text-danger">{error}</p>}
          <Button
            type="submit"
            disabled={signup.isPending || !email || !username || !displayName || !password}
          >
            {signup.isPending ? 'Creating account…' : 'Sign up'}
          </Button>
          <p className="text-center text-sm text-text-muted">
            Already have an account? <Link to="/login">Log in</Link>
          </p>
        </form>
      )}
    </div>
  )
}
