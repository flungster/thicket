import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { CollectionGrid } from './grid'
import { ViewTabs } from './view-tabs'

// jsdom lays out nothing; the virtualizer needs a scroll height (like grid.test.tsx).
beforeAll(() => {
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', { configurable: true, value: 600 })
})

// The space role the mock serves; tests switch it to VIEWER.
const spaceRole = vi.hoisted(() => ({ value: 'EDITOR' }))

afterEach(() => {
  cleanup()
  spaceRole.value = 'EDITOR'
})

const ROWS = [
  {
    id: 'r1',
    title: 'Row one',
    icon: null,
    position: 'a0',
    properties: { label: 'plain' },
    invalid: [],
    updatedAt: '2026-01-01T00:00:00Z',
    version: 1,
  },
]

vi.mock('../../api/client', () => {
  const ok = (data: unknown) => ({
    data,
    error: undefined,
    response: { ok: true, headers: { get: () => '"1"' } },
  })
  const GET = (path: string) => {
    if (path === '/spaces')
      return Promise.resolve(ok({ items: [{ id: 's1', myRole: spaceRole.value }] }))
    if (path === '/me') return Promise.resolve(ok({ role: 'USER' }))
    if (path.endsWith('/views')) {
      return Promise.resolve(
        ok({ items: [{ id: 'v1', name: 'All', type: 'TABLE', definition: {}, version: 1 }] }),
      )
    }
    if (path.endsWith('/schema')) {
      return Promise.resolve(ok({ properties: [{ key: 'label', name: 'Label', type: 'TEXT' }] }))
    }
    return Promise.resolve(ok({}))
  }
  const POST = (path: string) => {
    if (path.endsWith('/query'))
      return Promise.resolve(ok({ items: ROWS, pageLinks: [], total: 1 }))
    return Promise.resolve(ok({}))
  }
  return {
    api: { GET, POST, PUT: async () => ok({}), DELETE: async () => ok({}) },
    unwrap: async (request: Promise<unknown>) => {
      const result = (await request) as { data?: unknown; error?: unknown }
      if (result?.error) throw new Error('api error')
      return result?.data
    },
    toApiError: () => undefined,
  }
})

describe('comment text', () => {
  it('is not shown on screen in the view tabs and grid', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const { container } = render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ViewTabs pageId="p1" spaceId="s1" />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await screen.findByTestId('view-tab-All')
    // The grid renders inside the panel; wait for its editable toolbar.
    await screen.findByTestId('new-row-button')
    expect(container.textContent).not.toContain('//')
  })

  it('is not shown on screen in the grid alone', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const { container } = render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <CollectionGrid
            pageId="p1"
            spaceId="s1"
            canEdit
            view={{ id: 'v1', name: 'All', type: 'TABLE', definition: {}, version: 1 }}
          />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await screen.findByTestId('new-row-button')
    expect(container.textContent).not.toContain('//')
  })

  // F2 on the tab starts a rename from the keyboard (FE§7).
  it('renames a view when F2 is pressed on its tab', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ViewTabs pageId="p1" spaceId="s1" />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    const tab = await screen.findByTestId('view-tab-All')
    fireEvent.keyDown(tab, { key: 'F2' })
    const input = (await screen.findByTestId('view-rename-input')) as HTMLInputElement
    expect(input.value).toBe('All') // the draft starts with the current name.
  })

  it('hides view management and editing from viewers (COL§3.2)', async () => {
    spaceRole.value = 'VIEWER' // the mock answers a viewer role.
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ViewTabs pageId="p1" spaceId="s1" />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    const tab = await screen.findByTestId('view-tab-All')

    // No new view...
    expect(screen.queryByTestId('new-view-button')).toBeNull() // ... and no import button...
    expect(screen.queryByTestId('import-csv-button')).toBeNull() // ... while export stays...
    expect(screen.getByTestId('export-csv-button')).toBeTruthy()

    // The grid inside renders its rows without the editing controls.
    await screen.findByTestId('row-title-Row one')
    expect(screen.queryByTestId('new-row-button')).toBeNull()

    // Rename stays dead: F2 does not start it for viewers.
    fireEvent.keyDown(tab, { key: 'F2' })
    expect(screen.queryByTestId('view-rename-input')).toBeNull()
  })
})
