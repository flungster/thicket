// @vitest-environment node
//
// R1-F31 regression: openapi-fetch consumes the response body itself and
// returns the parsed body as `error`. unwrap must read that value — cloning
// the (already consumed) Response throws and silently degraded every API
// error to the INTERNAL default, so the auth guard never saw SETUP_REQUIRED
// and never redirected to /setup. These tests run the real openapi-fetch
// path against a stubbed fetch.
import createClient from 'openapi-fetch'
import type { paths } from './schema'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, unwrap } from './client'

const realFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = realFetch
})

function stubResponse(status: number, body: string, contentType = 'application/json') {
  globalThis.fetch = vi.fn(
    async () => new Response(body, { status, headers: { 'Content-Type': contentType } }),
  ) as unknown as typeof fetch
}

function client() {
  return createClient<paths>({ baseUrl: 'http://test.local/api/v1' })
}

describe('unwrap', () => {
  it('returns the parsed data on success', async () => {
    stubResponse(200, JSON.stringify({ id: 'u1', username: 'ann' }))
    const data = await unwrap(client().GET('/me'))
    expect(data).toMatchObject({ id: 'u1', username: 'ann' })
  })

  it('throws an ApiError carrying the error envelope', async () => {
    stubResponse(
      503,
      JSON.stringify({
        error: { code: 'SETUP_REQUIRED', message: 'Setup has not been completed yet.' },
      }),
    )
    let thrown: unknown
    try {
      await unwrap(client().GET('/me'))
    } catch (e) {
      thrown = e
    }
    expect(thrown).toBeInstanceOf(ApiError)
    const err = thrown as ApiError
    expect(err.status).toBe(503)
    expect(err.code).toBe('SETUP_REQUIRED')
    expect(err.message).toBe('Setup has not been completed yet.')
  })

  it('keeps endpoint details from the envelope', async () => {
    stubResponse(
      409,
      JSON.stringify({
        error: {
          code: 'VERSION_CONFLICT',
          message: 'conflict',
          details: { currentVersion: 7 },
        },
      }),
    )
    let thrown: unknown
    try {
      await unwrap(
        client().PUT('/pages/{pageId}', { params: { path: { pageId: 'p1' } }, body: {} }),
      )
    } catch (e) {
      thrown = e
    }
    const err = thrown as ApiError
    expect(err.code).toBe('VERSION_CONFLICT')
    expect(err.details).toEqual({ currentVersion: 7 })
  })

  it('falls back to INTERNAL for a non-envelope body', async () => {
    stubResponse(500, '<html>boom</html>', 'text/html')
    let thrown: unknown
    try {
      await unwrap(client().GET('/me'))
    } catch (e) {
      thrown = e
    }
    const err = thrown as ApiError
    expect(err.status).toBe(500)
    expect(err.code).toBe('INTERNAL')
    expect(err.message).toBe('Something went wrong.')
  })
})
