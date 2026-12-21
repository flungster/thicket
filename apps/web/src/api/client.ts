import createClient from 'openapi-fetch'
import type { components, paths } from './schema'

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
  const { data, response } = await result
  if (response.ok) return data as T
  return toApiError(response)
}

/** toApiError parses the error envelope from a non-2xx response. */
export async function toApiError(response: Response): Promise<never> {
  let code = 'INTERNAL'
  let message = 'Something went wrong.'
  let details: Record<string, unknown> | undefined
  try {
    const body = (await response.clone().json()) as ErrorEnvelope
    if (body?.error) {
      code = body.error.code
      message = body.error.message
      details = body.error.details as Record<string, unknown> | undefined
    }
  } catch {
    // Non-JSON error body: keep the defaults.
  }
  throw new ApiError(response.status, code, message, details)
}
