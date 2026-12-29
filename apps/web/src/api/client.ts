import createClient from 'openapi-fetch'
import type { components, paths } from './schema'
import { markMaintenance } from './maintenance'

/**
 * ApiError maps the API error envelope (specs/api.md §1.2) to a thrown value.
 * `code` is the machine-readable envelope code; `details` carries
 * endpoint-specific payloads (e.g. `fields`, `currentVersion`).
 */
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly details: Record<string, unknown> | undefined

  constructor(status: number, code: string, message: string, details?: Record<string, unknown>) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.details = details
  }
}

type ErrorEnvelope = components['schemas']['Error']

/** The shared API client. All server access goes through this instance. */
export const api = createClient<paths>({ baseUrl: '/api/v1' })

type Result<T> = Promise<{ data?: T; error?: unknown; response: Response }>

/**
 * unwrap turns an openapi-fetch result into data or a thrown ApiError, so
 * TanStack Query hooks deal with exceptions only. 2xx responses without a
 * body (204) resolve to undefined.
 */
export async function unwrap<T>(result: Result<T>): Promise<T> {
  const { data, error, response } = await result
  if (response.ok) return data as T
  return toApiError(response.status, error)
}

/**
 * toApiError maps a failed result to the thrown ApiError. openapi-fetch has
 * already consumed the response body and hands the parsed body back as
 * `error`, so we read that instead of re-reading the Response — a consumed
 * body cannot be cloned, and doing so silently turned every error into the
 * INTERNAL default: the auth guard never saw SETUP_REQUIRED.
 */
export function toApiError(status: number, body: unknown): never {
  let code = 'INTERNAL'
  let message = 'Something went wrong.'
  let details: Record<string, unknown> | undefined
  const envelope = body as ErrorEnvelope | null | undefined
  if (envelope && typeof envelope === 'object' && envelope.error) {
    code = envelope.error.code
    message = envelope.error.message
    details = envelope.error.details as Record<string, unknown> | undefined
  }
  // A restore is running: every screen yields to the maintenance page
  // (frontend.md, API§2.11 step 2).
  if (status === 503 && code === 'MAINTENANCE') markMaintenance()
  throw new ApiError(status, code, message, details)
}
