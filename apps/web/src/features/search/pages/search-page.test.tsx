import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, expect, it, vi } from 'vitest'

const get = vi.fn()
vi.mock('../../../api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../../api/client')>()),
  api: { GET: get },
}))

const { SearchPage } = await import('./search-page')

afterEach(() => {
  cleanup()
  get.mockReset()
})

const hit = {
  page: { id: 'p1', title: 'Zebra survey', isCollection: false },
  spaceName: 'Notes',
  snippet: '',
}

// R10-F04: the cutoff of "past week" and "past month" counts back from now.
// Taken anew on each render it made every answer start the next request.
it.each(['week', 'month', 'today'])('settles with "updated" set to %s', async (updated) => {
  const cutoffs: string[] = []
  get.mockImplementation(
    async (path: string, init?: { params: { query: Record<string, string> } }) => {
      if (path !== '/search') return { data: { items: [] }, response: new Response() }
      cutoffs.push(init!.params.query.updatedAfter)
      // A later answer, so that the clock has moved on by the next render.
      await new Promise((resolve) => setTimeout(resolve, 5))
      return { data: { items: [hit] }, response: new Response() }
    },
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={[`/search?q=zebra&updated=${updated}`]}>
        <SearchPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  await waitFor(() => expect(screen.getByText('Zebra survey')).toBeTruthy())
  await new Promise((resolve) => setTimeout(resolve, 200))
  expect(cutoffs).toHaveLength(1)
  expect(Date.parse(cutoffs[0])).toBeLessThan(Date.now())
  expect(screen.getByTestId('search-summary').textContent).toContain('1 result')
})
