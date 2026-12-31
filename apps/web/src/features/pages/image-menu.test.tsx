/**
 * Image menu copy tests (R9-F10): Copy link uses lib/clipboard, which works
 * over plain HTTP via the legacy path; a failed copy says so with a toast.
 */
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ImageMenuItems } from './image-menu'

const toastSpy = vi.hoisted(() => vi.fn())
vi.mock('../../components/ui/toast', () => ({ useToast: () => ({ toast: toastSpy }) }))
vi.mock('../../components/ui/context-menu', () => ({
  ContextMenuItem: ({ onSelect, children }: { onSelect?: () => void; children?: ReactNode }) => (
    <button role="menuitem" onClick={onSelect}>
      {children}
    </button>
  ),
  ContextMenuSeparator: () => null,
}))

afterEach(() => {
  cleanup()
  toastSpy.mockClear()
  vi.restoreAllMocks()
})

function renderMenu(src: string) {
  render(<ImageMenuItems src={src} canRemove onRemove={() => {}} />)
  return screen.getByRole('menuitem', { name: 'Copy link' })
}

describe('ImageMenuItems copy (R9-F10)', () => {
  it('toasts when the clipboard is unavailable, as over plain HTTP', async () => {
    Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true })
    Object.defineProperty(document, 'execCommand', { value: () => false, configurable: true })

    fireEvent.click(renderMenu('https://example.com/pic.png'))
    await vi.waitFor(() => expect(toastSpy).toHaveBeenCalledWith('Could not copy the image link'))
  })

  it('copies an absolute URL through the modern API without a failure toast', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })

    fireEvent.click(renderMenu('pic.png'))
    await vi.waitFor(() =>
      expect(writeText).toHaveBeenCalledWith(`${window.location.origin}/pic.png`),
    )
    expect(toastSpy).not.toHaveBeenCalled()
  })
})

describe('ImageMenuItems download (R9-F21)', () => {
  function renderDownloadItem() {
    render(<ImageMenuItems src="https://example.com/pic.png" canRemove onRemove={() => {}} />)
    return screen.getByRole('menuitem', { name: 'Download image' })
  }

  it('toasts when the response is not ok, instead of saving an error body', async () => {
    const fetchSpy = vi.fn().mockResolvedValue({ ok: false, status: 404 })
    vi.stubGlobal('fetch', fetchSpy)

    fireEvent.click(renderDownloadItem())
    await vi.waitFor(() => expect(toastSpy).toHaveBeenCalledWith('Could not download the image'))

    // The error body is never read as a blob.
    expect(fetchSpy).toHaveBeenCalledTimes(1)
  })

  it('toasts when the fetch is rejected', async () => {
    const fetchSpy = vi.fn().mockRejectedValue(new Error('offline'))
    vi.stubGlobal('fetch', fetchSpy)

    fireEvent.click(renderDownloadItem())
    await vi.waitFor(() => expect(toastSpy).toHaveBeenCalledWith('Could not download the image'))
  })

  it('downloads silently when the response is ok', async () => {
    Object.defineProperty(URL, 'createObjectURL', {
      value: vi.fn(() => 'blob:test'),
      configurable: true,
    })
    Object.defineProperty(URL, 'revokeObjectURL', { value: vi.fn(), configurable: true })
    const fetchSpy = vi.fn().mockResolvedValue({ ok: true, blob: async () => new Blob(['x']) })
    vi.stubGlobal('fetch', fetchSpy)

    fireEvent.click(renderDownloadItem())
    await vi.waitFor(() => expect(fetchSpy).toHaveBeenCalled())
    expect(toastSpy).not.toHaveBeenCalled()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })
})

describe('ImageMenuItems icons (R9-F17)', () => {
  it('shows an icon on every item', () => {
    render(<ImageMenuItems src="https://example.com/pic.png" canRemove onRemove={() => {}} />)
    for (const name of ['Open image', 'Download image', 'Copy link', 'Remove image']) {
      expect(screen.getByRole('menuitem', { name }).querySelector('svg')).not.toBeNull()
    }
  })

  it('shows an icon on the viewer items too', () => {
    render(
      <ImageMenuItems src="https://example.com/pic.png" canRemove={false} onRemove={() => {}} />,
    )
    for (const name of ['Open image', 'Download image', 'Copy link']) {
      expect(screen.getByRole('menuitem', { name }).querySelector('svg')).not.toBeNull()
    }
  })
})
