import { useNavigate, useSearchParams } from 'react-router'
import { LoginForm } from '../components/login-form'

/** LoginPage: the public login screen; honours ?next= after signing in. */
export function LoginPage() {
  const [searchParams] = useSearchParams()
  const navigate = useNavigate()
  const next = searchParams.get('next') ?? '/'

  return (
    <div className="flex h-screen flex-col items-center justify-center gap-6 bg-bg">
      <h1 className="text-xl font-semibold text-text">Log in to Thicket</h1>
      <LoginForm onSuccess={() => navigate(next, { replace: true })} />
    </div>
  )
}
