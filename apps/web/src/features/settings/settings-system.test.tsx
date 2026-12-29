import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import createClient from 'openapi-fetch'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { paths } from '../../api/schema'
import { RetentionPage } from './retention-page'
import { SystemPage } from './system-page'

// The client binds fetch at module load; the stub comes through globalThis
// (the pattern of backups-page.test.tsx).
vi.mock('../../api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../api/client')>()),
  api: createClient<paths>({
    baseUrl: 'http://test.local/api/v1',
    fetch: (request) => globalThis.fetch(request),
  }),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

interface Route {
  method?: string
  match: string
  body: unknown
  status?: number
}

/** Routes the fetch stub by method + URL substring and records requests. */
function stubApi(routes: Route[]) {
  const requests: { method: string; url: string; body: unknown }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      let body: unknown
      try {
        body = JSON.parse(await request.clone().text())
      } catch {
        body = undefined
      }
      requests.push({ method: request.method, url: request.url, body })
      for (const route of routes) {
        if (
          (!route.method || route.method === request.method) &&
          request.url.includes(route.match)
        ) {
          return route.body === null
            ? new Response(null, { status: route.status ?? 200 })
            : new Response(JSON.stringify(route.body), {
                status: route.status ?? 200,
                headers: { 'Content-Type': 'application/json' },
              })
        }
      }
      return new Response('{}', { status: 500, headers: { 'Content-Type': 'application/json' } })
    }),
  )
  return requests
}

const adminMe = { match: '/me', method: 'GET', body: { id: 'u1', role: 'ADMIN' } }

function renderPage(element: React.ReactElement) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>{element}</MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('SystemPage', () => {
  it('shows the update check switch and saves it', async () => {
    const requests = stubApi([
      adminMe,
      { match: '/settings', method: 'GET', body: { 'updates.check_enabled': true } },
      { match: '/settings', method: 'PATCH', body: { 'updates.check_enabled': false } },
    ])
    renderPage(<SystemPage />)

    const checkbox = await waitFor(() => screen.getByTestId('updates.check_enabled'))
    expect((checkbox as HTMLInputElement).checked).toBe(true)
    expect(screen.getByText(/newest release on GitHub/)).toBeTruthy()

    fireEvent.click(checkbox)
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(
        requests.some(
          (r) =>
            r.method === 'PATCH' &&
            (r.body as Record<string, unknown> | undefined)?.['updates.check_enabled'] === false,
        ),
      ).toBe(true),
    )
  })
})

describe('RetentionPage last purge run', () => {
  const retentionDefaults = {
    'retention.trash_days': 30,
    'retention.revisions_days': 0,
    'retention.sessions_days': 30,
    'retention.jobs_days': 14,
    'retention.page_views_days': 90,
    'retention.deleted_records_days': 90,
    'retention.purge_time': '03:30',
  }

  it('shows the timestamp and row counts of the last run', async () => {
    stubApi([
      adminMe,
      { match: '/settings', method: 'GET', body: retentionDefaults },
      {
        match: '/system/jobs',
        method: 'GET',
        body: {
          items: [
            {
              id: 'j1',
              kind: 'PURGE',
              status: 'SUCCEEDED',
              createdAt: '2026-01-01T03:30:00Z',
              result: {
                finishedAt: '2026-01-01T03:31:00Z',
                counts: { pages: 3, revisions: 12, sessions: 0, jobs: 1 },
              },
            },
          ],
        },
      },
    ])
    renderPage(<RetentionPage />)

    const block = await waitFor(() => screen.getByTestId('last-purge-run'))
    expect(block.textContent).toContain('3 pages')
    expect(block.textContent).toContain('12 revisions')
    // Zero-count tables stay out of the sentence.
    expect(block.textContent).not.toContain('0 sessions')
  })

  it('says nothing to remove when every count is zero', async () => {
    stubApi([
      adminMe,
      { match: '/settings', method: 'GET', body: retentionDefaults },
      {
        match: '/system/jobs',
        method: 'GET',
        body: {
          items: [
            {
              id: 'j1',
              kind: 'PURGE',
              status: 'SUCCEEDED',
              createdAt: '2026-01-01T03:30:00Z',
              result: { finishedAt: '2026-01-01T03:31:00Z', counts: { pages: 0 } },
            },
          ],
        },
      },
    ])
    renderPage(<RetentionPage />)

    const block = await waitFor(() => screen.getByTestId('last-purge-run'))
    expect(block.textContent).toContain('nothing to remove')
  })
})
