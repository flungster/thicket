import { useState, type FormEvent } from 'react'
import { ApiError } from '../../../api/client'
import { Button } from '../../../components/ui/button'
import { Input } from '../../../components/ui/input'
import { Label } from '../../../components/ui/label'
import { useLogin } from '../api'

/** LoginForm: email or username plus password; reports API errors inline. */
export function LoginForm({ onSuccess }: { onSuccess: () => void }) {
  const [login, setLogin] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const loginMutation = useLogin()

  function submit(e: FormEvent) {
    e.preventDefault()
    setError(null)
    loginMutation.mutate(
      { login, password },
      {
        onSuccess: () => onSuccess(),
        onError: (err) =>
          setError(
            err instanceof ApiError && err.status === 429
              ? 'Too many attempts. Try again later.'
              : err instanceof ApiError && err.status === 401
                ? 'Email or password is incorrect.'
                : 'Something went wrong.',
          ),
      },
    )
  }

  return (
    <form onSubmit={submit} className="flex w-80 flex-col gap-3">
      <div className="flex flex-col gap-1">
        <Label htmlFor="login">Email or username</Label>
        <Input
          id="login"
          value={login}
          onChange={(e) => setLogin(e.target.value)}
          autoComplete="username"
          autoFocus
        />
      </div>
      <div className="flex flex-col gap-1">
        <Label htmlFor="password">Password</Label>
        <Input
          id="password"
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="current-password"
        />
      </div>
      {error && <p className="text-sm text-danger">{error}</p>}
      <Button type="submit" disabled={loginMutation.isPending || !login || !password}>
        {loginMutation.isPending ? 'Signing in…' : 'Log in'}
      </Button>
    </form>
  )
}
