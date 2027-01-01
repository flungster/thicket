import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { act } from 'react'
import { afterEach, describe, expect, it } from 'vitest'
import { PropertiesPanel } from './properties-panel'
import { requestPropertiesAdd } from './properties-request'

afterEach(cleanup)

describe('PropertiesPanel visibility (V1.2-T11)', () => {
  it('renders nothing for a page without properties', () => {
    render(<PropertiesPanel properties={{}} onPatch={() => {}} />)
    expect(screen.queryByTestId('properties-panel')).toBeNull()
  })

  it('opens with rows when properties exist', () => {
    render(<PropertiesPanel properties={{ status: 'draft' }} onPatch={() => {}} />)
    expect(screen.getByTestId('properties-panel')).toBeTruthy()
    expect(screen.getByTestId('property-row')).toBeTruthy()
  })

  it('opens with an empty row when the menu asks for Add property', () => {
    render(<PropertiesPanel properties={{}} onPatch={() => {}} />)
    expect(screen.queryByTestId('properties-panel')).toBeNull()
    act(() => requestPropertiesAdd())
    expect(screen.getByTestId('properties-panel')).toBeTruthy()
    // The request lands as an empty, focusable row ready for typing.
    expect(screen.getByTestId('property-row')).toBeTruthy()
    expect(screen.getByLabelText<HTMLInputElement>('Property name')).toBeTruthy()
  })

  it('collection rows show the panel even with no properties', () => {
    render(<PropertiesPanel properties={{}} onPatch={() => {}} forceOpen />)
    expect(screen.getByTestId('properties-panel')).toBeTruthy()
    expect(screen.queryByTestId('property-row')).toBeNull()
  })

  it('hides the add affordance from readers', () => {
    render(<PropertiesPanel properties={{ status: 'draft' }} onPatch={() => {}} readOnly />)
    expect(screen.getByTestId('properties-panel')).toBeTruthy()
    expect(screen.queryByTestId('property-add')).toBeNull()
  })

  it('folds again once the last property is removed', () => {
    let properties: Record<string, unknown> = { status: 'draft' }
    const { rerender } = render(<PropertiesPanel properties={properties} onPatch={() => {}} />)
    expect(screen.getByTestId('properties-panel')).toBeTruthy()
    fireEvent.click(screen.getByTestId('property-remove-status'))
    // Removing the only property happens through onPatch upstream; the panel
    // follows the prop it is given.
    properties = {}
    rerender(<PropertiesPanel properties={properties} onPatch={() => {}} />)
    expect(screen.queryByTestId('properties-panel')).toBeNull()
  })
})
