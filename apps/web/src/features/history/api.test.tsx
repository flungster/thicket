import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { HistoryDrawer } from './history-drawer'

const summary = (version: number) => ({
  id: `r${version}`,
  pageVersion: version,
  title: 'Doc',
  author: null,
  createdAt: '2026-01-01T00:00:00Z',
})

vi.mock('../../api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../api/client')>()),
  api: {
    GET: async (_path: string, options: { params: { query?: { cursor?: string } } }) => ({
      data: options.params.query?.cursor
        ? { items: [summary(1)] }
        : { items: [summary(2)], nextCursor: 'older' },
      response: new Response(),
    }),
  },
}))

afterEach(cleanup)

describe('page history', () => {
  it('loads older revisions on request', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <HistoryDrawer
          pageId="p1"
          open
          onClose={() => {}}
          currentContent=""
          version={2}
          onRestored={() => {}}
        />
      </QueryClientProvider>,
    )
    await screen.findByTestId('history-item-2')
    fireEvent.click(screen.getByRole('button', { name: 'Load more' }))
    expect(await screen.findByTestId('history-item-1')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Load more' })).toBeNull()
  })
})
