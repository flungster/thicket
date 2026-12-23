import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../api/client'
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
  afterEach(() => {
    vi.useRealTimers()
  })

  async function type(hook: ReturnType<typeof open>, markdown: string) {
    await act(async () => {
      hook.result.current.edit({ markdown })
      hook.result.current.flush()
      await vi.advanceTimersByTimeAsync(0)
    })
  }

  const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))

  it('keeps one retry, however many saves failed', async () => {
    vi.useFakeTimers()
    savePage.mockRejectedValue(new TypeError('offline'))
    const hook = open()
    await type(hook, 'one')
    await type(hook, 'two')
    await type(hook, 'three')
    savePage.mockClear()
    await wait(5_000)
    expect(savePage).toHaveBeenCalledTimes(1)
    expect(savePage).toHaveBeenLastCalledWith(
      'p1',
      1,
      expect.objectContaining({ contentMd: 'three' }),
    )
  })

  it('stops retrying once the page is closed', async () => {
    vi.useFakeTimers()
    savePage.mockRejectedValue(new TypeError('offline'))
    const hook = open()
    await type(hook, 'one')
    hook.unmount()
    savePage.mockClear()
    await wait(30_000)
    expect(savePage).not.toHaveBeenCalled()
  })

  it.each([
    [401, 'Sign in again to save.'],
    [403, 'You can no longer edit this page.'],
    [404, 'This page no longer exists.'],
  ])('reports a %i instead of retrying', async (status, message) => {
    vi.useFakeTimers()
    savePage.mockRejectedValue(new ApiError(status, 'X', 'server message'))
    const hook = open()
    await type(hook, 'one')
    await wait(30_000)
    expect(savePage).toHaveBeenCalledTimes(1)
    expect(hook.result.current.rejected).toBe(message)
  })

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
