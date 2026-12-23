import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../api/client'
import { HistoryDrawer } from './history-drawer'

const failure = vi.hoisted(() => ({ error: undefined as unknown }))
vi.mock('./api', () => ({
  useRevisions: () => ({
    data: {
      pages: [
        {
          items: [{ id: 'r1', pageVersion: 1, createdAt: '2026-01-01T00:00:00Z', author: null }],
        },
      ],
    },
    isError: false,
  }),
  useRevision: (_page: string, id: string | null) => ({
    data: id ? { id, pageVersion: 1, contentMd: 'old', title: 'Doc', frontmatterRaw: '' } : null,
  }),
  useRestoreRevision: () => ({
    mutate: () => {},
    isPending: false,
    error: failure.error,
    reset: () => {},
  }),
}))

afterEach(cleanup)

describe('HistoryDrawer', () => {
  it.each([
    [409, 'This page was changed elsewhere. Reload it, then restore.'],
    [403, 'You can no longer edit this page.'],
  ])('says why a restore failed with %i', (status, message) => {
    failure.error = new ApiError(status, 'X', 'server message')
    render(
      <HistoryDrawer
        pageId="p1"
        open
        onClose={() => {}}
        currentContent="new"
        version={2}
        onRestored={() => {}}
      />,
    )
    fireEvent.click(screen.getByTestId('history-item-1'))
    expect(screen.getByRole('alert').textContent).toBe(message)
  })
})
