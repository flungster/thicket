import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { useEffect, useState } from 'react'
import { MemoryRouter, useLocation } from 'react-router'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

const page = {
  spaceId: '22222222-2222-4222-8222-222222222222',
  hasChildren: false,
  isCollection: false,
  updatedAt: '2026-01-01T00:00:00Z',
}
const fakeHits = [
  { ...page, id: '11111111-1111-4111-8111-111111111111', title: 'Quokka conservation notes' },
]
const fakeRecent = [{ ...page, id: '33333333-3333-4333-8333-333333333333', title: 'Old note' }]

// Suggest resolves one render late, like a real network round trip.
let suggestData: typeof fakeHits | undefined
const recentData: typeof fakeRecent = fakeRecent

vi.mock('../api', () => ({
  useSuggest: (q: string) => ({ data: q === 'quokka' ? suggestData : undefined }),
}))
vi.mock('../../pages/api', () => ({
  useRecent: () => ({ pages: recentData, isLoading: false }),
}))
vi.mock('../../spaces/api', () => ({
  useSpaces: () => ({
    data: [
      {
        id: '22222222-2222-4222-8222-222222222222',
        name: 'Notes',
        slug: 'notes',
        visibility: 'PRIVATE',
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z',
      },
    ],
  }),
}))

const { QuickSwitcher } = await import('./quick-switcher')

function Loc() {
  const loc = useLocation()
  return <div data-testid="loc">{loc.pathname}</div>
}

beforeAll(() => {
  // jsdom lacks the two DOM APIs cmdk's list uses.
  globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver
  Element.prototype.scrollIntoView = () => {}
})

afterEach(cleanup)

describe('QuickSwitcher', () => {
  it('⌘K opens it and Enter opens the top async suggestion', async () => {
    suggestData = undefined
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    function Driver() {
      const [, setTick] = useState(0)
      useEffect(() => {
        setTimeout(() => {
          suggestData = fakeHits
          setTick((t) => t + 1)
        }, 50)
      }, [])
      return <QuickSwitcher />
    }
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/']}>
          <Driver />
          <Loc />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    fireEvent.keyDown(document, { key: 'k', metaKey: true })
    const input = await screen.findByRole('combobox')

    // Empty query: the recent list.
    expect(screen.getByText('Old note')).toBeTruthy()

    fireEvent.change(input, { target: { value: 'quokka' } })
    await screen.findByText('Quokka conservation notes')
    fireEvent.keyDown(input, { key: 'Enter' })

    await waitFor(() =>
      expect(screen.getByTestId('loc').textContent).toBe('/p/11111111-1111-4111-8111-111111111111'),
    )
  })
})

describe('QuickSwitcher actions', () => {
  it('offers "New page" before anything is typed', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <QuickSwitcher />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    fireEvent.keyDown(document, { key: 'k', metaKey: true })
    await screen.findByRole('combobox')
    expect(screen.getByText('New page')).toBeTruthy()
  })
})
