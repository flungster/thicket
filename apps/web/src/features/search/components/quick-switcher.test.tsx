import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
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

// The scoped space's own recent pages (GET /spaces/{id}/recent).
const spaceRecent = [
  {
    page: { ...page, id: '55555555-5555-4555-8555-555555555555', title: 'Space note' },
    excerpt: '',
  },
]

// The current page and the caller's rights on it (FE§8.5 palette actions).
const fakeCurrent = { ...page, id: '44444444-4444-4444-8444-444444444444', title: 'Current' }
let currentPage: typeof fakeCurrent | undefined
let currentCanEdit = true
const duplicateMutate = vi.fn()

vi.mock('../api', () => ({
  useSuggest: (q: string) => ({ data: q === 'quokka' ? suggestData : undefined }),
}))
vi.mock('../../pages/api', () => ({
  useRecent: () => ({ pages: recentData, isLoading: false }),
  // The component disables the query off page routes; the mock honours that
  // so "/" renders no current-page actions.
  usePage: (_id: string, opts: { enabled?: boolean } = {}) => ({
    data: opts.enabled ? currentPage : undefined,
  }),
}))
vi.mock('../../tree/api', () => ({
  useCreatePage: () => ({ mutate: vi.fn() }),
  useDuplicatePage: () => ({ mutate: duplicateMutate }),
}))
vi.mock('../../pages/history-request', () => ({
  requestHistoryOpen: vi.fn(),
}))
vi.mock('../../sharing/api', () => ({
  usePageShare: () => ({ isLoading: false, isError: false }),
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
  useCanEdit: () => ({ canEdit: currentCanEdit }),
  useSpaceRecent: (spaceId?: string) => ({ data: spaceId ? spaceRecent : undefined }),
}))

const { QuickSwitcher } = await import('./quick-switcher')
const { requestSwitcherOpen } = await import('../switcher-request')

function Loc() {
  const loc = useLocation()
  return <div data-testid="loc">{loc.pathname + loc.search}</div>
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

// R10-F12: opened from a space home it stays in that space (FE§3.2).
describe('QuickSwitcher limited to a space', () => {
  const spaceId = page.spaceId

  function renderSwitcher() {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter initialEntries={['/s/notes']}>
          <QuickSwitcher />
          <Loc />
        </MemoryRouter>
      </QueryClientProvider>,
    )
  }

  it("lists the space's recent pages before anything is typed", async () => {
    renderSwitcher()
    act(() => requestSwitcherOpen(spaceId))
    await screen.findByRole('combobox')
    expect(screen.getByText('Space note')).toBeTruthy()
    expect(screen.queryByText('Old note')).toBeNull()
  })

  it('keeps the space when it hands over to the search page', async () => {
    renderSwitcher()
    act(() => requestSwitcherOpen(spaceId))
    fireEvent.change(await screen.findByRole('combobox'), { target: { value: 'a & b' } })
    fireEvent.click(screen.getByText('Search for “a & b”'))
    expect(screen.getByTestId('loc').textContent).toBe(`/search?q=a%20%26%20b&spaceId=${spaceId}`)
  })

  it('covers every space again the next time', async () => {
    renderSwitcher()
    act(() => requestSwitcherOpen(spaceId))
    fireEvent.keyDown(await screen.findByRole('combobox'), { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('combobox')).toBeNull())
    act(() => requestSwitcherOpen())
    fireEvent.change(await screen.findByRole('combobox'), { target: { value: 'x' } })
    fireEvent.click(screen.getByText('Search for “x”'))
    expect(screen.getByTestId('loc').textContent).toBe('/search?q=x')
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

  /** Opens the palette on a page route with the given rights. */
  async function openOnPage({ canEdit = true }: { canEdit?: boolean } = {}) {
    currentPage = fakeCurrent
    currentCanEdit = canEdit
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter initialEntries={['/p/44444444-4444-4444-8444-444444444444']}>
          <QuickSwitcher />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    fireEvent.keyDown(document, { key: 'k', metaKey: true })
    await screen.findByRole('combobox')
  }

  afterEach(() => {
    currentPage = undefined
    currentCanEdit = true
    duplicateMutate.mockClear()
  })

  it('lists the current page actions for an editor (FE§8.5)', async () => {
    await openOnPage()
    for (const label of ['Move to', 'Duplicate', 'Export', 'History', 'Publish']) {
      expect(screen.getByText(label)).toBeTruthy()
    }
  })

  it('leaves out the edit actions for a viewer', async () => {
    await openOnPage({ canEdit: false })
    expect(screen.getByText('Export')).toBeTruthy()
    expect(screen.getByText('History')).toBeTruthy()
    expect(screen.getByText('Publish')).toBeTruthy()
    for (const label of ['Move to', 'Duplicate']) {
      expect(screen.queryByText(label)).toBeNull()
    }
  })

  it('duplicates the current page without opening anything', async () => {
    await openOnPage()
    fireEvent.click(screen.getByText('Duplicate'))
    expect(duplicateMutate).toHaveBeenCalledWith(fakeCurrent.id)
    // The palette closed; no dialog opened.
    expect(screen.queryByRole('combobox')).toBeNull()
  })

  it('shows no page actions off page routes', async () => {
    currentPage = fakeCurrent
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter initialEntries={['/']}>
          <QuickSwitcher />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    fireEvent.keyDown(document, { key: 'k', metaKey: true })
    await screen.findByRole('combobox')
    expect(screen.queryByText('Duplicate')).toBeNull()
    expect(screen.queryByText('History')).toBeNull()
  })
})
