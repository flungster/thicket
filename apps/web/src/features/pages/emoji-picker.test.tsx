import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { ComponentProps } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EmojiPicker } from './emoji-picker'

afterEach(cleanup)

function renderPicker(value: string | null = null) {
  const onSelect = vi.fn()
  const onRemove = vi.fn()
  const onClose = vi.fn()
  const props: ComponentProps<typeof EmojiPicker> = { value, onSelect, onRemove, onClose }
  render(<EmojiPicker {...props} />)
  return { onSelect, onRemove, onClose }
}

describe('EmojiPicker', () => {
  it('shows the remove option only when an icon is set', () => {
    renderPicker(null)
    expect(screen.queryByTestId('emoji-remove')).toBeNull()

    cleanup()
    renderPicker('🎉')
    expect(screen.getByTestId('emoji-remove')).toBeTruthy()
  })

  it('filters the grid through the search box', () => {
    renderPicker()
    const grid = screen.getByTestId('emoji-picker')
    // The full set renders (a few hundred buttons with emoji labels).
    expect(grid.querySelectorAll('button[aria-label]').length).toBeGreaterThan(100)

    fireEvent.change(screen.getByTestId('emoji-search'), { target: { value: 'pizza' } })
    const buttons = Array.from(grid.querySelectorAll('button[aria-label]'))
    expect(buttons).toHaveLength(1)
    expect(buttons[0].getAttribute('title')).toContain('pizza')
  })

  it('selects an emoji and closes', () => {
    const { onSelect, onClose } = renderPicker()
    fireEvent.change(screen.getByTestId('emoji-search'), { target: { value: 'rocket' } })
    fireEvent.click(screen.getByRole('button', { name: /rocket/ }))
    expect(onSelect).toHaveBeenCalledWith('🚀')
    expect(onClose).toHaveBeenCalled()
  })

  it('removes the icon and closes', () => {
    const { onRemove, onClose } = renderPicker('🎉')
    fireEvent.click(screen.getByTestId('emoji-remove'))
    expect(onRemove).toHaveBeenCalled()
    expect(onClose).toHaveBeenCalled()
  })

  it('closes on Escape', () => {
    const { onClose } = renderPicker()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(onClose).toHaveBeenCalled()
  })
})
