import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PropertyRow } from './property-row'

afterEach(cleanup)

describe('PropertyRow', () => {
  it('reverts an existing property on Escape', () => {
    const onCommit = vi.fn()
    render(
      <PropertyRow
        originalKey="status"
        initialKey="status"
        initialValue="draft"
        onCommit={onCommit}
        onRemove={() => {}}
        onCancel={() => {}}
      />,
    )
    const key = screen.getByLabelText<HTMLInputElement>('Property name')
    const value = screen.getByLabelText<HTMLInputElement>('Property value')
    fireEvent.change(key, { target: { value: 'state' } })
    fireEvent.change(value, { target: { value: 'done' } })
    fireEvent.keyDown(value, { key: 'Escape' })
    expect(key.value).toBe('status')
    expect(value.value).toBe('draft')
    fireEvent.blur(value)
    expect(onCommit).toHaveBeenLastCalledWith('status', 'status', 'draft')
  })
})
