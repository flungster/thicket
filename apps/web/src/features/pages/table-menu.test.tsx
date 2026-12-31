/**
 * Table menu icon tests (R9-F17): every row and column item shows its label
 * with an icon, per FE§8.2 "shows its label, icon".
 */
import { cleanup, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TableColMenuItems, TableRowMenuItems } from './table-menu'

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
})

const ROW_OPS = [
  'table:row-above',
  'table:row-below',
  'table:row-move-up',
  'table:row-move-down',
  'table:row-delete',
]

const COL_OPS = [
  'table:col-left',
  'table:col-right',
  'table:col-move-left',
  'table:col-move-right',
  'table:align-left',
  'table:align-center',
  'table:align-right',
  'table:col-delete',
]

describe('TableRowMenuItems icons (R9-F17)', () => {
  it('shows an icon on every item', () => {
    render(<TableRowMenuItems tableOps={ROW_OPS} onRun={() => {}} />)
    for (const name of [
      'Insert row above',
      'Insert row below',
      'Move row up',
      'Move row down',
      'Delete row',
    ]) {
      expect(screen.getByRole('menuitem', { name }).querySelector('svg')).not.toBeNull()
    }
  })

  it('shows icons on a filtered list', () => {
    render(<TableRowMenuItems tableOps={['table:row-above']} onRun={() => {}} />)
    expect(
      screen.getByRole('menuitem', { name: 'Insert row above' }).querySelector('svg'),
    ).not.toBeNull()
  })
})

describe('TableColMenuItems icons (R9-F17)', () => {
  it('shows an icon on every item', () => {
    render(<TableColMenuItems tableOps={COL_OPS} onRun={() => {}} />)
    for (const name of [
      'Insert column left',
      'Insert column right',
      'Move column left',
      'Move column right',
      'Align left',
      'Align center',
      'Align right',
      'Delete column',
    ]) {
      expect(screen.getByRole('menuitem', { name }).querySelector('svg')).not.toBeNull()
    }
  })

  it('shows icons on a filtered list', () => {
    render(<TableColMenuItems tableOps={['table:align-left']} onRun={() => {}} />)
    expect(screen.getByRole('menuitem', { name: 'Align left' }).querySelector('svg')).not.toBeNull()
  })
})
