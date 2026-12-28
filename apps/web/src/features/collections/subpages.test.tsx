import { cleanup, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { SubpagesSection } from './subpages'

vi.mock('../tree/api', () => ({
  useChildren: () => ({ data: [{ id: 'c1', title: 'Child', icon: null }] }),
}))

afterEach(cleanup)

function renderBelow(...ancestors: { isCollection: boolean }[]) {
  const breadcrumbs = ancestors.map((a, i) => ({ id: `a${i}`, title: 'Above', icon: null, ...a }))
  const page = { id: 'p1', spaceId: 's1', breadcrumbs } as components['schemas']['Page']
  render(
    <MemoryRouter>
      <SubpagesSection page={page} />
    </MemoryRouter>,
  )
}

describe('SubpagesSection', () => {
  it('lists the subpages of a row and of a page below one', () => {
    renderBelow({ isCollection: true }, { isCollection: false })
    expect(screen.getByRole('link', { name: 'Child' }).getAttribute('href')).toBe('/p/c1')
  })

  it('stays away where the sidebar shows them', () => {
    renderBelow({ isCollection: false })
    expect(screen.queryByTestId('subpages-section')).toBeNull()
  })
})
