import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import createClient from 'openapi-fetch'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { paths } from '../../api/schema'
import { LogsPage } from './logs-page'
import { StatusPage } from './status-page'
import { TasksPage } from './tasks-page'
import { compareVersions } from './api'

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
  window.localStorage.clear()
})

interface Route {
  method?: string
  match: string
  body: unknown
  status?: number
}

/** Routes the fetch stub by method + URL substring and records requests. */
function stubApi(routes: Route[]) {
  const requests: { method: string; url: string }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      requests.push({ method: request.method, url: request.url })
      for (const route of routes) {
        if (
          (!route.method || route.method === method(request)) &&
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

function method(request: Request): string {
  return request.method
}

const adminMe = { match: '/me', method: 'GET', body: { id: 'u1', role: 'ADMIN' } }

const statusBody = {
  version: '0.6.0',
  commit: 'abc123',
  schemaVersion: '20260101',
  postgresVersion: 'PostgreSQL 18.7',
  dbSizeBytes: 8 * 1024 * 1024,
  dataDirFreeBytes: 2 * 1024 * 1024 * 1024,
  uptimeSeconds: 7300,
  health: [
    { name: 'database', ok: true },
    { name: 'freeSpace', ok: false, message: 'only 1073741824 bytes free' },
  ],
}

function renderPage(element: React.ReactElement) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>{element}</MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('StatusPage', () => {
  it('shows the version facts and the health checks', async () => {
    stubApi([adminMe, { match: '/system/status', method: 'GET', body: statusBody }])
    renderPage(<StatusPage />)

    await waitFor(() => expect(screen.getByTestId('system-status-page')).toBeTruthy())
    await waitFor(() => expect(screen.getByTestId('health-list')).toBeTruthy())
    expect(screen.getByText('0.6.0')).toBeTruthy()
    expect(screen.getByText('abc123')).toBeTruthy()
    expect(screen.getByText('PostgreSQL 18.7')).toBeTruthy()
    // The failing check carries its message.
    expect(screen.getByText(/only 1073741824 bytes free/)).toBeTruthy()
    expect(screen.getAllByText('failed').length).toBe(1)
  })

  it('tells non-admins that the pages are admins only', async () => {
    stubApi([
      { match: '/me', method: 'GET', body: { id: 'u2', role: 'VIEWER' } },
      { match: '/system/status', method: 'GET', body: statusBody },
    ])
    renderPage(<StatusPage />)
    await waitFor(() => expect(screen.getByText('Admins only.')).toBeTruthy())
  })
})

describe('TasksPage', () => {
  const jobsBody = {
    items: [
      {
        id: 'j1',
        kind: 'BACKUP',
        status: 'FAILED',
        error: 'disk full',
        createdAt: '2026-01-01T00:00:00Z',
        finishedAt: '2026-01-01T00:00:05Z',
      },
      {
        id: 'j2',
        kind: 'EXPORT',
        status: 'SUCCEEDED',
        createdAt: '2026-01-01T00:00:00Z',
      },
    ],
    nextCursor: 'cursor-1',
  }

  it('lists the jobs newest first with the error column', async () => {
    stubApi([adminMe, { match: '/system/jobs', method: 'GET', body: jobsBody }])
    renderPage(<TasksPage />)

    await waitFor(() => expect(screen.getByTestId('jobs-table')).toBeTruthy())
    expect(screen.getByText('disk full')).toBeTruthy()
    // FAILED appears in the row (the filter <option> adds a second match).
    expect(screen.getByTestId('jobs-table').textContent).toContain('FAILED')
  })

  it('filters by status and loads the next page', async () => {
    const requests = stubApi([
      adminMe,
      { match: '/system/jobs', method: 'GET', body: jobsBody },
      { match: '/system/jobs?status=FAILED', method: 'GET', body: { items: [] } },
      { match: '/system/jobs', method: 'GET', body: { items: [jobsBody.items[1]] } },
    ])
    renderPage(<TasksPage />)
    await waitFor(() => expect(screen.getByTestId('load-more')).toBeTruthy())

    // Load more follows the cursor.
    fireEvent.click(screen.getByTestId('load-more'))
    await waitFor(() => expect(requests.some((r) => r.url.includes('cursor=cursor-1'))).toBe(true))

    // The status filter narrows the listing.
    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'FAILED' } })
    await waitFor(() => expect(requests.some((r) => r.url.includes('status=FAILED'))).toBe(true))
  })
})

describe('LogsPage', () => {
  const logBody = {
    items: [
      { time: '2026-01-01T00:00:00Z', level: 'INFO', message: 'login ok' },
      { time: '2026-01-01T00:00:01Z', level: 'ERROR', message: 'backup failed' },
    ],
  }

  it('shows the buffered lines', async () => {
    stubApi([adminMe, { match: '/system/logs', method: 'GET', body: logBody }])
    renderPage(<LogsPage />)

    await waitFor(() => expect(screen.getByTestId('log-lines')).toBeTruthy())
    expect(screen.getByText('login ok')).toBeTruthy()
    expect(screen.getByText('backup failed')).toBeTruthy()
  })

  it('filters by level', async () => {
    const requests = stubApi([
      adminMe,
      { match: '/system/logs', method: 'GET', body: logBody },
      { match: '/system/logs?level=WARN', method: 'GET', body: { items: [logBody.items[1]] } },
    ])
    renderPage(<LogsPage />)
    await waitFor(() => expect(screen.getByTestId('log-lines')).toBeTruthy())

    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'WARN' } })
    await waitFor(() => expect(requests.some((r) => r.url.includes('level=WARN'))).toBe(true))
  })
})

describe('UpdateNotice', () => {
  const updateBody = { current: '0.6.0', latest: '0.7.0', releaseUrl: 'https://example.test/r' }

  it('shows a dismissible notice while a newer release is cached', async () => {
    stubApi([
      adminMe,
      { match: '/system/status', method: 'GET', body: statusBody },
      { match: '/system/update', method: 'GET', body: updateBody },
    ])
    renderPage(<StatusPage />)

    const notice = await waitFor(() => screen.getByTestId('update-notice'))
    expect(notice.textContent).toContain('Update available: 0.7.0')

    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(screen.queryByTestId('update-notice')).toBeNull())
    // The dismissal sticks for this release, not the running version.
    expect(window.localStorage.getItem('thicket.update-dismissed')).toBe('0.7.0')
  })

  it('stays quiet when current is up to date', async () => {
    stubApi([
      adminMe,
      { match: '/system/status', method: 'GET', body: statusBody },
      { match: '/system/update', method: 'GET', body: { current: '0.7.0', latest: '0.7.0' } },
    ])
    renderPage(<StatusPage />)
    await waitFor(() => expect(screen.getByTestId('health-list')).toBeTruthy())
    expect(screen.queryByTestId('update-notice')).toBeNull()
  })
})

describe('compareVersions', () => {
  it('orders versions numerically, ignoring v and pre-release suffixes', () => {
    expect(compareVersions('0.6.0', '0.7.0')).toBeLessThan(0)
    expect(compareVersions('v1.10.0', '1.9.0')).toBeGreaterThan(0)
    expect(compareVersions('0.6.0', 'v0.6.0')).toBe(0)
    expect(compareVersions('0.6.0', '0.7.0-rc1')).toBeLessThan(0)
  })
})

// V1.2-T10c: loading states are skeletons, not text (R10-F13).
it.each([
  ['/system/logs', <LogsPage key="logs" />],
  ['/system/jobs', <TasksPage key="tasks" />],
] as const)('%s shows a skeleton while it loads', async (path, element) => {
  stubApi([adminMe])
  const answer = globalThis.fetch
  vi.stubGlobal('fetch', (request: Request) =>
    request.url.includes(path) ? new Promise(() => {}) : answer(request),
  )
  renderPage(element)
  expect((await screen.findAllByTestId('skeleton-block')).length).toBeGreaterThan(0)
  expect(screen.queryByText(/Loading (logs|jobs)/)).toBeNull()
})
