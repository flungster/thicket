import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import createClient from 'openapi-fetch'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { paths } from '../../api/schema'
import { ExportDialog } from './export-dialog'

// The client binds fetch at module load; the stub comes through globalThis.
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

/** Routes the fetch stub by URL substring; records the POST bodies. */
function stubApi(routes: Record<string, unknown>, posts: unknown[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      const url = request.url
      if (request.method === 'POST') {
        posts.push(await request.json())
      }
      for (const [match, body] of Object.entries(routes)) {
        if (url.includes(match)) {
          return new Response(JSON.stringify(body), {
            headers: { 'Content-Type': 'application/json' },
          })
        }
      }
      return new Response('{}', { status: 500, headers: { 'Content-Type': 'application/json' } })
    }),
  )
}

function renderDialog(props: React.ComponentProps<typeof ExportDialog>) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <ExportDialog {...props} />
    </QueryClientProvider>,
  )
}

describe('ExportDialog', () => {
  it('enqueues the page export and offers the download when the job succeeds', async () => {
    const posts: unknown[] = []
    stubApi(
      {
        '/exports/formats': { items: ['MARKDOWN_ZIP'] },
        '/exports': { jobId: 'job-1' },
        '/jobs/job-1': {
          id: 'job-1',
          kind: 'EXPORT',
          status: 'SUCCEEDED',
          createdAt: '2026-01-01T00:00:00Z',
        },
      },
      posts,
    )
    const onClose = vi.fn()
    renderDialog({ target: { kind: 'page', pageId: 'page-1' }, onClose })

    // The offered format is there and the default scope is the page itself.
    await waitFor(() =>
      expect((screen.getByTestId('export-start') as HTMLButtonElement).disabled).toBe(false),
    )

    // "With subpages" widens the scope to PAGE_TREE.
    fireEvent.click(screen.getByTestId('export-scope-tree'))
    fireEvent.click(screen.getByTestId('export-start'))

    await waitFor(() => expect(posts).toHaveLength(1))
    expect(posts[0]).toMatchObject({ scope: 'PAGE_TREE', pageId: 'page-1', format: 'MARKDOWN_ZIP' })

    // The finished job offers the download and a close.
    await waitFor(() => expect(screen.getByTestId('export-download')).toBeDefined())
    fireEvent.click(screen.getByTestId('export-close'))
    expect(onClose).toHaveBeenCalled()
  })

  it('starts a space export without a scope choice', async () => {
    const posts: unknown[] = []
    stubApi(
      {
        '/exports/formats': { items: ['MARKDOWN_ZIP'] },
        '/exports': { jobId: 'job-2' },
        '/jobs/job-2': {
          id: 'job-2',
          kind: 'EXPORT',
          status: 'QUEUED',
          createdAt: '2026-01-01T00:00:00Z',
        },
      },
      posts,
    )
    renderDialog({ target: { kind: 'space', spaceId: 'space-1' }, onClose: vi.fn() })

    await waitFor(() =>
      expect((screen.getByTestId('export-start') as HTMLButtonElement).disabled).toBe(false),
    )
    expect(screen.queryByTestId('export-scope')).toBeNull()
    fireEvent.click(screen.getByTestId('export-start'))

    await waitFor(() => expect(posts).toHaveLength(1))
    expect(posts[0]).toMatchObject({ scope: 'SPACE', spaceId: 'space-1' })

    // While the job runs, the dialog shows progress and no download yet.
    await waitFor(() => expect(screen.getByTestId('export-running')).toBeDefined())
    expect(screen.queryByTestId('export-download')).toBeNull()
  })
})
