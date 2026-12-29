import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import createClient from 'openapi-fetch'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { paths } from '../../api/schema'
import { ToastProvider } from '../../components/ui/toast'
import { BackupsPage } from './backups-page'

// The client binds fetch at module load; the stub comes through globalThis
// (the pattern of publish-dialog.test.tsx).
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
      requests.push({ method, url: request.url, body })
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

const settingsMap = {
  'backup.enabled': true,
  'backup.time': '03:00',
  'backup.keep': 7,
  'export.scheduled_markdown_enabled': false,
  'export.scheduled_markdown_time': '04:00',
  'export.scheduled_markdown_keep': 3,
}

const backupItem = {
  name: 'thicket-backup-20261229-030000-scheduled.zip',
  sizeBytes: 2048,
  createdAt: '2026-12-29T03:00:00Z',
  appVersion: 'v0.6.0',
  kind: 'SCHEDULED',
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <ToastProvider>
        <MemoryRouter>
          <BackupsPage />
        </MemoryRouter>
      </ToastProvider>
    </QueryClientProvider>,
  )
}

describe('BackupsPage', () => {
  it('shows the backup settings, the archives and the last restore', async () => {
    stubApi([
      { match: '/settings', method: 'GET', body: settingsMap },
      {
        match: '/me',
        method: 'GET',
        body: { id: 'u1', role: 'ADMIN', displayName: 'Ann' },
      },
      {
        match: '/backups',
        method: 'GET',
        body: {
          items: [backupItem],
          lastRestore: { state: 'failed', backupName: backupItem.name, error: 'pg_restore broke' },
        },
      },
    ])
    renderPage()

    // The settings form keeps the export keys and gains the backup keys.
    await waitFor(() => expect(screen.getByTestId('backup.keep')).toBeTruthy())
    expect(screen.getByTestId('backup.time')).toBeTruthy()
    expect(screen.getByTestId('export.scheduled_markdown_keep')).toBeTruthy()

    // The archive list and the last-restore outcome.
    await waitFor(() => expect(screen.getByTestId('backup-item')).toBeTruthy())
    expect(screen.getByText('Scheduled · 2 KiB · v0.6.0')).toBeTruthy()
    expect(screen.getByTestId('last-restore').textContent).toContain(
      'Restore of thicket-backup-20261229-030000-scheduled.zip failed',
    )
  })

  it('enqueues a backup from "Back up now"', async () => {
    const requests = stubApi([
      { match: '/settings', method: 'GET', body: settingsMap },
      { match: '/me', method: 'GET', body: { id: 'u1', role: 'ADMIN' } },
      { match: '/backups', method: 'GET', body: { items: [] } },
      { match: '/backups', method: 'POST', body: { jobId: 'j1' }, status: 202 },
    ])
    renderPage()

    const button = await waitFor(() => {
      const b = screen.getByTestId('backup-now')
      if ((b as HTMLButtonElement).disabled) throw new Error('still loading')
      return b
    })
    fireEvent.click(button)

    await waitFor(() =>
      expect(requests.some((r) => r.method === 'POST' && r.url.endsWith('/backups'))).toBe(true),
    )
  })

  it('deletes only after confirming and restores only with RESTORE typed', async () => {
    const requests = stubApi([
      { match: '/settings', method: 'GET', body: settingsMap },
      { match: '/me', method: 'GET', body: { id: 'u1', role: 'ADMIN' } },
      { match: '/backups', method: 'GET', body: { items: [backupItem] } },
      { match: '/backups/', method: 'DELETE', body: null, status: 204 },
      { match: '/restore', method: 'POST', body: null, status: 202 },
    ])
    renderPage()
    await waitFor(() => expect(screen.getByTestId('backup-item')).toBeTruthy())

    // Delete: the file goes only after the confirmation dialog.
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(screen.getByTestId('confirm-delete')).toBeTruthy())
    expect(requests.some((r) => r.method === 'DELETE' && r.url.includes(backupItem.name))).toBe(
      false,
    )
    fireEvent.click(screen.getByTestId('confirm-delete'))
    await waitFor(() =>
      expect(requests.some((r) => r.method === 'DELETE' && r.url.includes(backupItem.name))).toBe(
        true,
      ),
    )

    // Restore: the button stays disabled until RESTORE is typed.
    fireEvent.click(screen.getByRole('button', { name: 'Restore backup' }))
    const restore = await waitFor(() => screen.getByTestId('confirm-restore'))
    expect((restore as HTMLButtonElement).disabled).toBe(true)
    fireEvent.change(screen.getByTestId('restore-confirm'), {
      target: { value: 'RESTORE' },
    })
    await waitFor(() =>
      expect((screen.getByTestId('confirm-restore') as HTMLButtonElement).disabled).toBe(false),
    )
    fireEvent.click(screen.getByTestId('confirm-restore'))
    await waitFor(() =>
      expect(requests.some((r) => r.method === 'POST' && r.url.includes('/restore'))).toBe(true),
    )
  })
})
