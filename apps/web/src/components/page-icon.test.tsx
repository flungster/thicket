/** PageIcon (V1.2-T08): the emoji when there is one, the drawn page or
 * collection icon otherwise. */
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { PageIcon } from './page-icon'

describe('PageIcon', () => {
  it('shows the emoji when the page has one', () => {
    const { container } = render(<PageIcon icon="🚀" />)
    expect(container.textContent).toBe('🚀')
    expect(screen.queryByRole('img')).toBeNull()
  })

  it('draws the page icon when there is no emoji', () => {
    const { container } = render(<PageIcon icon={null} />)
    expect(container.textContent).toBe('')
    expect(container.querySelector('svg')).not.toBeNull()
  })

  it('draws the table icon for collections', () => {
    const { container } = render(<PageIcon icon={null} isCollection />)
    const svg = container.querySelector('svg')
    expect(svg).not.toBeNull()
    // The collection fallback is the Table icon: its paths differ from the
    // plain-page FileText icon.
    expect(svg?.innerHTML).not.toBe(
      render(<PageIcon icon={null} />).container.querySelector('svg')?.innerHTML,
    )
  })
})
