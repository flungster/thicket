import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import createClient from 'openapi-fetch'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { paths } from '../../api/schema'
import { ToastProvider } from '../../components/ui/toast'
import { PublishDialog } from './publish-dialog'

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
        body = await request.clone().json()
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

const page = {
  id: 'p1',
  spaceId: 's1',
  title: 'Doc',
  hasChildren: true,
  isCollection: false,
  updatedAt: '2026-01-01T00:00:00Z',
}

function renderDialog() {
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <PublishDialog pageId="p1" onClose={() => {}} />
    </QueryClientProvider>,
  )
}

describe('PublishDialog', () => {
  it('warns that subpages are included and publishes the page', async () => {
    const requests = stubApi([
      { match: '/pages/p1', body: page },
      { match: '/shares', method: 'GET', body: { items: [] } },
      {
        match: '/shares',
        method: 'POST',
        status: 201,
        body: {
          id: 'sh1',
          pageId: 'p1',
          url: 'http://test.local/share/tok',
          expiresAt: null,
          hasPassword: false,
        },
      },
    ])
    renderDialog()

    // FE§3: the dialog warns that all subpages are included.
    expect(await screen.findByText(/Publishing shares this page and all its subpages/)).toBeTruthy()

    fireEvent.click(screen.getByTestId('publish-button'))
    await waitFor(() => {
      const post = requests.find((r) => r.method === 'POST' && r.url.includes('/shares'))
      expect(post).toBeTruthy()
      expect(post?.body).toMatchObject({ pageId: 'p1' })
    })
  })

  it('shows the link, the expired note and offers unpublish', async () => {
    const requests = stubApi([
      { match: '/pages/p1', body: page },
      {
        match: '/shares',
        method: 'GET',
        body: {
          items: [
            {
              id: 'sh1',
              pageId: 'p1',
              url: 'https://example.com/share/tok',
              // Expired shares stay listed until changed or removed (API§2.8).
              expiresAt: '2020-01-01T00:00:00Z',
              hasPassword: true,
            },
          ],
        },
      },
      { match: '/shares/sh1', method: 'DELETE', body: null, status: 204 },
    ])
    renderDialog()

    expect(await screen.findByDisplayValue('https://example.com/share/tok')).toBeTruthy()
    expect(screen.getByTestId('expired-note')).toBeTruthy()
    // The password is hashed on the server; the UI only says it is set.
    expect(screen.getByText('A password is set.')).toBeTruthy()

    fireEvent.click(screen.getByTestId('unpublish'))
    await waitFor(() => {
      expect(requests.some((r) => r.method === 'DELETE' && r.url.includes('/shares/sh1'))).toBe(
        true,
      )
    })
  })

  it('copies via fallback when navigator.clipboard is missing (R5-F25)', async () => {
    // A plain-HTTP origin: the clipboard API is not exposed.
    Object.defineProperty(window.navigator, 'clipboard', { value: undefined, configurable: true })
    const execCommand = vi.fn(() => true)
    Object.defineProperty(document, 'execCommand', { value: execCommand, configurable: true })

    stubApi([
      { match: '/pages/p1', body: page },
      {
        match: '/shares',
        method: 'GET',
        body: {
          items: [
            {
              id: 'sh1',
              pageId: 'p1',
              url: 'https://example.com/share/tok',
              expiresAt: null,
              hasPassword: false,
            },
          ],
        },
      },
    ])

    render(
      <QueryClientProvider
        client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
      >
        <ToastProvider>
          <PublishDialog pageId="p1" onClose={() => {}} />
        </ToastProvider>
      </QueryClientProvider>,
    )

    await screen.findByDisplayValue('https://example.com/share/tok')
    fireEvent.click(screen.getByTestId('copy-link'))

    await waitFor(() => expect(execCommand).toHaveBeenCalledWith('copy'))
    // The success toast proves the fallback was treated as a copy, not an error.
    expect(await screen.findByText('Link copied')).toBeTruthy()
  })
})
