import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import createClient from 'openapi-fetch'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { paths } from '../../api/schema'
import { ToastProvider } from '../../components/ui/toast'
import { TagsSettingsPage } from './tags-settings-page'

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
      const method = request.method
      let body: unknown
      try {
        body = JSON.parse(await request.clone().text())
      } catch {
        body = undefined
      }
      requests.push({ method: method as string, url: request.url, body })
      for (const route of routes) {
        if ((!route.method || route.method === method) && request.url.includes(route.match)) {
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

const TAGS = {
  items: [
    { name: 'guides', pageCount: 2 },
    { name: 'manual', pageCount: 1 },
  ],
}
const ERROR = (message: string) => ({ error: { code: 'CONFLICT', message } })
// The settings layout renders nothing until /me answers ADMIN.
const ME = { method: 'GET', match: '/me', body: { id: 'u1', role: 'ADMIN' } }

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <ToastProvider>
        <MemoryRouter>
          <TagsSettingsPage />
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
}

async function waitTable() {
  await waitFor(() => expect(screen.getByTestId('tags-table')).toBeTruthy())
}

describe('TagsSettingsPage', () => {
  // V1.2-T10c: loading states are skeletons, not text (R10-F13).
  it('shows a skeleton while the tags load', async () => {
    stubApi([ME])
    const answer = globalThis.fetch
    vi.stubGlobal('fetch', (request: Request) =>
      request.url.includes('/tags') ? new Promise(() => {}) : answer(request),
    )
    renderPage()
    await screen.findByTestId('tags-settings')
    expect(screen.getAllByTestId('skeleton-block').length).toBeGreaterThan(0)
  })

  it('lists the tags with their page counts', async () => {
    stubApi([ME, { method: 'GET', match: '/tags', body: TAGS }])
    renderPage()
    await waitTable()
    expect(screen.getByText('guides').textContent).toBe('guides')
    expect(screen.getByText('manual').textContent).toBe('manual')
    expect(screen.getByText('2')).toBeTruthy()
    expect(screen.getByText('1')).toBeTruthy()
  })

  it('renames a tag through the inline field and polls the job', async () => {
    const requests = stubApi([
      ME,
      { method: 'GET', match: '/tags', body: TAGS },
      {
        method: 'POST',
        match: '/tags/rename',
        body: { jobId: 'job-1' },
      },
      { match: '/jobs/job-1', body: { id: 'job-1', kind: 'TAG_CHANGE', status: 'SUCCEEDED' } },
    ])
    renderPage()
    await waitTable()

    fireEvent.click(screen.getByTestId('rename-button-guides'))
    const input = screen.getByTestId('rename-input')
    fireEvent.change(input, { target: { value: 'handbook' } })
    fireEvent.click(screen.getByText('Save'))

    await waitFor(() =>
      expect(
        requests.some(
          (r) =>
            r.method === 'POST' &&
            r.url.includes('/tags/rename') &&
            JSON.stringify(r.body) === JSON.stringify({ name: 'guides', to: 'handbook' }),
        ),
      ).toBe(true),
    )
    // The job is polled and the list refreshes once it succeeded.
    await waitFor(() => expect(requests.some((r) => r.url.includes('/jobs/job-1'))).toBe(true))
    await waitFor(() =>
      expect(requests.filter((r) => r.url.endsWith('/tags')).length).toBeGreaterThan(1),
    )
  })

  it('shows the server message when the rename conflicts', async () => {
    stubApi([
      ME,
      { method: 'GET', match: '/tags', body: TAGS },
      {
        method: 'POST',
        match: '/tags/rename',
        status: 409,
        body: ERROR('Another tag is already called handbook.'),
      },
    ])
    renderPage()
    await waitTable()

    fireEvent.click(screen.getByTestId('rename-button-guides'))
    fireEvent.change(screen.getByTestId('rename-input'), { target: { value: 'handbook' } })
    fireEvent.click(screen.getByText('Save'))

    await waitFor(() =>
      expect(screen.getByTestId('tag-action-error').textContent).toBe(
        'Another tag is already called handbook.',
      ),
    )
  })

  it('merges a tag into a chosen one', async () => {
    const requests = stubApi([
      ME,
      { method: 'GET', match: '/tags', body: TAGS },
      { method: 'POST', match: '/tags/merge', body: { jobId: 'job-2' } },
      { match: '/jobs/job-2', body: { id: 'job-2', kind: 'TAG_CHANGE', status: 'SUCCEEDED' } },
    ])
    renderPage()
    await waitTable()

    fireEvent.click(screen.getByTestId('merge-button-guides'))
    const select = screen.getByTestId('merge-select') as HTMLSelectElement
    fireEvent.change(select, { target: { value: 'manual' } })
    fireEvent.click(screen.getByTestId('merge-confirm'))

    await waitFor(() =>
      expect(
        requests.some(
          (r) =>
            r.method === 'POST' &&
            r.url.includes('/tags/merge') &&
            JSON.stringify(r.body) === JSON.stringify({ name: 'guides', into: 'manual' }),
        ),
      ).toBe(true),
    )
  })

  it('keeps non-admins out of the page', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (request: Request) =>
        request.url.includes('/me')
          ? new Response(JSON.stringify({ id: 'u2', role: 'MEMBER' }), {
              status: 200,
              headers: { 'Content-Type': 'application/json' },
            })
          : new Response('{}', { status: 200 }),
      ),
    )
    renderPage()
    await waitFor(() => expect(screen.getByText('Admins only.')).toBeTruthy())
    expect(screen.queryByTestId('tags-table')).toBeNull()
  })

  it('deletes a tag after the confirm dialog', async () => {
    const requests = stubApi([
      ME,
      { method: 'GET', match: '/tags', body: TAGS },
      { method: 'POST', match: '/tags/delete', body: { jobId: 'job-3' } },
      { match: '/jobs/job-3', body: { id: 'job-3', kind: 'TAG_CHANGE', status: 'SUCCEEDED' } },
    ])
    renderPage()
    await waitTable()

    fireEvent.click(screen.getByTestId('delete-button-guides'))
    fireEvent.click(screen.getByTestId('delete-confirm'))

    await waitFor(() =>
      expect(
        requests.some(
          (r) =>
            r.method === 'POST' &&
            r.url.includes('/tags/delete') &&
            JSON.stringify(r.body) === JSON.stringify({ name: 'guides' }),
        ),
      ).toBe(true),
    )
  })
})
