import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Skeleton } from './skeleton'

describe('Skeleton', () => {
  it('announces itself as a status with an accessible name', () => {
    render(<Skeleton label="Loading groups" />)
    const status = screen.getByRole('status', { name: 'Loading groups' })
    expect(status).toBeTruthy()
    // The blocks are decorative; the sr-only text carries the state.
    expect(status.textContent).toContain('Loading groups…')
  })

  it('renders three pulsing bg-hover blocks by default', () => {
    const { container } = render(<Skeleton />)
    const blocks = container.querySelectorAll('[data-testid="skeleton-block"]')
    expect(blocks.length).toBe(3)
    for (const block of blocks) {
      expect(block.className).toContain('bg-bg-hover')
      // motion-safe drops the pulse when reduced motion is asked for.
      expect(block.className).toContain('motion-safe:animate-pulse')
    }
  })
})
