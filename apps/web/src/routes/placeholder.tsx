import { Link } from 'react-router'

/** Placeholder screens; real ones land with their milestone tasks. */
export function Placeholder({ title }: { title: string }) {
  return (
    <div className="mx-auto max-w-3xl p-6">
      <h1 className="mb-2 text-xl font-semibold text-text">{title}</h1>
      <p className="text-sm text-text-muted">This screen is not built yet.</p>
    </div>
  )
}

export function NotFound() {
  return (
    <div className="mx-auto max-w-3xl p-6">
      <h1 className="mb-2 text-xl font-semibold text-text">Page not found</h1>
      <p className="text-sm text-text-muted">
        <Link to="/" className="text-accent hover:underline">
          Go home
        </Link>
      </p>
    </div>
  )
}
