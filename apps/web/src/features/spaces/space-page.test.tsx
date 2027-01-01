import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import createClient from 'openapi-fetch'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, expect, it, vi } from 'vitest'
import type { paths } from '../../api/schema'
import { ToastProvider } from '../../components/ui/toast'
import { BreadcrumbsProvider } from '../../components/layout/breadcrumbs'

// The client binds fetch at module load; the stub comes through globalThis.
vi.mock('../../api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../api/client')>()),
  api: createClient<paths>({
    baseUrl: 'http://test.local/api/v1',
    fetch: (request) => globalThis.fetch(request),
  }),
}))

const { SpacePage } = await import('./space-page')

const SPACE_ID = 'aaaaaaaa-1111-4111-8111-111111111111'
const PAGE_ID = 'bbbbbbbb-2222-4222-8222-222222222222'

interface SpaceOverrides {
  myRole?: 'OWNER' | 'EDITOR' | 'VIEWER'
  description?: string | null
}

/**
 * Routes a fetch stub by URL path suffix: /spaces/…/tree and /spaces/…/recent
 * would otherwise match the plain /spaces list rule. The longest matching
 * suffix wins.
 */
function routeFetch(routes: Record<string, unknown>): typeof fetch {
  return (async (input: RequestInfo | URL) => {
    const url = typeof input === 'string' || input instanceof URL ? input : input.url
    const pathname = new URL(url).pathname
    const longest = Object.entries(routes)
      .filter(([match]) => pathname.endsWith(match))
      .sort((a, b) => b[0].length - a[0].length)[0]
    if (longest) {
      return new Response(JSON.stringify(longest[1]), {
        headers: { 'Content-Type': 'application/json' },
      })
    }
    return new Response('{}', { status: 500, headers: { 'Content-Type': 'application/json' } })
  }) as typeof fetch
}

function stubApi(routes: Record<string, unknown>) {
  vi.stubGlobal('fetch', vi.fn(routeFetch(routes)))
}

function spaceRoutes(overrides: SpaceOverrides = {}) {
  return {
    '/me': { id: 'u1', displayName: 'Ann', username: 'ann', role: 'MEMBER' },
    'api/v1/spaces': {
      items: [
        {
          id: SPACE_ID,
          slug: 'homelab-wiki',
          name: 'Homelab wiki',
          description: overrides.description ?? 'Everything about the lab.',
          icon: null,
          visibility: 'PRIVATE',
          myRole: overrides.myRole ?? 'EDITOR',
          createdAt: '2026-01-01T00:00:00Z',
          updatedAt: '2026-01-01T00:00:00Z',
        },
      ],
    },
    '/tree': {
      items: [
        {
          id: PAGE_ID,
          spaceId: SPACE_ID,
          title: 'Network',
          hasChildren: true,
          childCount: 2,
          isCollection: false,
          updatedAt: '2026-01-02T00:00:00Z',
        },
      ],
    },
    '/recent': {
      items: [
        {
          page: {
            id: PAGE_ID,
            spaceId: SPACE_ID,
            title: 'Network',
            hasChildren: true,
            isCollection: false,
            updatedAt: new Date().toISOString(),
          },
          excerpt: 'Segments for cameras, IoT and the lab.',
        },
      ],
    },
  }
}

function renderPage() {
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <BreadcrumbsProvider>
        <ToastProvider>
          <MemoryRouter initialEntries={['/s/homelab-wiki']}>
            <Routes>
              <Route path="/s/:spaceSlug" element={<SpacePage />} />
              <Route path="/p/:pageId" element={<div>page screen</div>} />
            </Routes>
          </MemoryRouter>
        </ToastProvider>
      </BreadcrumbsProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

it('shows the name, description, recent cards and root pages with counts', async () => {
  stubApi(spaceRoutes())
  renderPage()
  expect((await screen.findByTestId('space-title')).textContent).toBe('Homelab wiki')
  expect(screen.getByText('Everything about the lab.')).toBeTruthy()
  // The recent card: title, excerpt and a "when".
  const recent = within(await screen.findByTestId('space-recent'))
  expect(recent.getByText('Network')).toBeTruthy()
  expect(recent.getByText('Segments for cameras, IoT and the lab.')).toBeTruthy()
  // The root page with its subpage count.
  const roots = within(screen.getByTestId('space-root-pages'))
  expect(roots.getByRole('link', { name: 'Network' })).toBeTruthy()
  expect(roots.getByText('2 pages')).toBeTruthy()
})

it('offers the find field and the + for editors', async () => {
  stubApi(spaceRoutes())
  renderPage()
  await screen.findByTestId('space-title')
  expect(screen.getByTestId('space-find-field').textContent).toContain(
    'Find or start a page in Homelab wiki',
  )
  expect(screen.getByTestId('space-new-page-button')).toBeTruthy()
})

it('hides the + from readers', async () => {
  stubApi(spaceRoutes({ myRole: 'VIEWER' }))
  renderPage()
  await screen.findByTestId('space-title')
  expect(screen.getByTestId('space-find-field')).toBeTruthy()
  expect(screen.queryByTestId('space-new-page-button')).toBeNull()
})

it('renders an empty space without recent cards', async () => {
  stubApi({
    ...spaceRoutes(),
    '/tree': { items: [] },
    '/recent': { items: [] },
  })
  renderPage()
  await screen.findByTestId('space-title')
  expect(screen.queryByTestId('space-recent')).toBeNull()
  const roots = within(screen.getByTestId('space-root-pages'))
  expect(roots.getByText(/No pages yet/)).toBeTruthy()
})

it('the + creates a root page and opens it', async () => {
  let createdBody: Record<string, unknown> | undefined
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const request =
        typeof input === 'object' && 'method' in input ? input : new Request(input, init)
      const pathname = new URL(request.url).pathname
      if (request.method === 'POST' && pathname.endsWith('/pages')) {
        createdBody = (await request.json()) as Record<string, unknown>
        return new Response(JSON.stringify({ id: PAGE_ID }), {
          headers: { 'Content-Type': 'application/json' },
        })
      }
      return routeFetch(spaceRoutes())(input)
    }),
  )
  renderPage()
  fireEvent.click(await screen.findByTestId('space-new-page-button'))
  await waitFor(() => expect(createdBody).toBeTruthy())
  expect(createdBody).toMatchObject({ spaceId: SPACE_ID, title: 'Untitled' })
  expect(createdBody!.parentId ?? null).toBeNull()
})
