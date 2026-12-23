import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { usePageSave } from './use-page-save'

const savePage = vi.hoisted(() => vi.fn())
vi.mock('./api', () => ({ savePage, trackSave: () => {} }))

const PAGE = {
  id: 'p1',
  version: 1,
  title: 'Doc',
  contentMd: 'old',
  frontmatterRaw: '',
} as never

function open() {
  const client = new QueryClient()
  return renderHook(
    () =>
      usePageSave('p1', PAGE, {
        prepare: () => undefined,
        onReplaced: () => {},
        onLinks: () => {},
      }),
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    },
  )
}

describe('usePageSave', () => {
  beforeEach(() => {
    localStorage.clear()
    savePage.mockReset()
    savePage.mockResolvedValue({ version: 2, links: [] })
  })

  it('flushes an edit made before React has re-rendered', async () => {
    const hook = open()
    await act(async () => {
      hook.result.current.edit({ markdown: 'new' })
      hook.result.current.flush()
    })
    expect(savePage).toHaveBeenCalledWith('p1', 1, expect.objectContaining({ contentMd: 'new' }))
  })
})
