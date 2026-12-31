/**
 * Link menu copy tests (R9-F10): Copy link uses lib/clipboard, which works
 * over plain HTTP via the legacy path; a failed copy says so with a toast.
 */
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { LinkMenuItems } from './link-menu'

const toastSpy = vi.hoisted(() => vi.fn())
vi.mock('../../components/ui/toast', () => ({ useToast: () => ({ toast: toastSpy }) }))
vi.mock('../../components/ui/context-menu', () => ({
  ContextMenuItem: ({ onSelect, children }: { onSelect?: () => void; children?: ReactNode }) => (
    <button role="menuitem" onClick={onSelect}>
      {children}
    </button>
  ),
  // LINK_MENU has no separators; the export is imported for ActionMenuItems.
  ContextMenuSeparator: () => null,
}))

afterEach(() => {
  cleanup()
  toastSpy.mockClear()
  vi.restoreAllMocks()
})

function renderMenu(href: string) {
  render(<LinkMenuItems href={href} canEdit onEdit={() => {}} onRemove={() => {}} />)
  return screen.getByRole('menuitem', { name: 'Copy link' })
}

describe('LinkMenuItems copy (R9-F10)', () => {
  it('toasts when the clipboard is unavailable, as over plain HTTP', async () => {
    // No modern API and no working legacy path: an insecure-origin copy.
    Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true })
    Object.defineProperty(document, 'execCommand', { value: () => false, configurable: true })

    fireEvent.click(renderMenu('https://example.com/x'))
    await vi.waitFor(() => expect(toastSpy).toHaveBeenCalledWith('Could not copy the link'))
  })

  it('copies through the modern API without a failure toast', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })

    fireEvent.click(renderMenu('https://example.com/x'))
    await vi.waitFor(() => expect(writeText).toHaveBeenCalledWith('https://example.com/x'))
    expect(toastSpy).not.toHaveBeenCalled()
  })
})

describe('LinkMenuItems icons (R9-F17)', () => {
  it('shows an icon on every item', () => {
    render(
      <LinkMenuItems href="https://example.com" canEdit onEdit={() => {}} onRemove={() => {}} />,
    )
    for (const name of ['Open link', 'Edit link', 'Copy link', 'Remove link']) {
      expect(screen.getByRole('menuitem', { name }).querySelector('svg')).not.toBeNull()
    }
  })

  it('shows an icon on the viewer items too', () => {
    render(
      <LinkMenuItems
        href="https://example.com"
        canEdit={false}
        onEdit={() => {}}
        onRemove={() => {}}
      />,
    )
    for (const name of ['Open link', 'Copy link']) {
      expect(screen.getByRole('menuitem', { name }).querySelector('svg')).not.toBeNull()
    }
  })
})
