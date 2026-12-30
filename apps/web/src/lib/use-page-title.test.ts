import { describe, expect, it, afterEach } from 'vitest'
import { renderHook } from '@testing-library/react'
import { usePageTitle } from './use-page-title'

describe('usePageTitle (FE§8.5)', () => {
  afterEach(() => {
    document.title = 'Thicket'
  })

  it('shows the page title with the app name', () => {
    renderHook(() => usePageTitle('Axolotl guide'))
    expect(document.title).toBe('Axolotl guide · Thicket')
  })

  it('falls back to the app title without a page title', () => {
    renderHook(() => usePageTitle(null))
    expect(document.title).toBe('Thicket')
  })

  it('updates when the title changes', () => {
    const { rerender } = renderHook(({ t }) => usePageTitle(t), {
      initialProps: { t: 'One' },
    })
    expect(document.title).toBe('One · Thicket')
    rerender({ t: 'Two' })
    expect(document.title).toBe('Two · Thicket')
  })

  it('restores the app title on unmount', () => {
    const { unmount } = renderHook(() => usePageTitle('Axolotl guide'))
    unmount()
    expect(document.title).toBe('Thicket')
  })
})
