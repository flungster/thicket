/**
 * Shared Page-menu tests (R9-F27): the tree rows and the TopBar build their
 * Page menus through one hook, so its ops reach the right mutations and its
 * "Turn back into page" dialog confirms through useTurnBackIntoPage.
 */
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'

const deletePageMutate = vi.hoisted(() => vi.fn())
const duplicatePageMutate = vi.hoisted(() => vi.fn())
const convertMutate = vi.hoisted(() => vi.fn())
const turnBackMutate = vi.hoisted(() => vi.fn())

vi.mock('./api', () => ({
  useDeletePage: () => ({ mutate: deletePageMutate }),
  useDuplicatePage: () => ({ mutate: duplicatePageMutate }),
}))
vi.mock('../collections/api', () => ({
  useConvertToCollection: () => ({ mutate: convertMutate }),
  useTurnBackIntoPage: () => ({ mutate: turnBackMutate }),
}))
vi.mock('../favorites/api', () => ({ useFavoriteToggle: () => ({ mutate: vi.fn() }) }))
vi.mock('../../components/ui/toast', () => ({ useToast: () => ({ toast: vi.fn() }) }))

import { usePageMenuActions } from './page-menu'
import type { components } from '../../api/schema'

type PageSummary = components['schemas']['PageSummary']

const NODE: PageSummary = {
  id: 'p1',
  spaceId: 's1',
  parentId: null,
  title: 'Page one',
  icon: null,
  isCollection: true,
  hasChildren: false,
  updatedAt: '2026-01-01T00:00:00Z',
}

afterEach(() => {
  cleanup()
  deletePageMutate.mockClear()
  duplicatePageMutate.mockClear()
  convertMutate.mockClear()
  turnBackMutate.mockClear()
})

function Harness({
  children,
  performRename = () => {},
}: {
  children: (actions: ReturnType<typeof usePageMenuActions>) => ReactNode
  performRename?: () => void
}) {
  const actions = usePageMenuActions({ page: NODE, createSubpage: () => {}, performRename })
  return <>{children(actions)}</>
}

describe('usePageMenuActions (R9-F27)', () => {
  it('sends duplicate and delete through the shared mutations', async () => {
    render(
      <Harness>
        {(actions) => (
          <>
            <button onClick={() => actions.ops.duplicatePage()}>duplicate</button>
            <button onClick={actions.ops.deletePage}>delete</button>
          </>
        )}
      </Harness>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'duplicate' }))
    expect(duplicatePageMutate).toHaveBeenCalledWith(NODE.id)

    fireEvent.click(screen.getByRole('button', { name: 'delete' }))
    expect(deletePageMutate).toHaveBeenCalledWith(NODE.id, expect.anything())
  })

  it('opens the shared turn-back dialog and confirms through useTurnBackIntoPage', async () => {
    render(
      <Harness>
        {(actions) => (
          <>
            {actions.dialogs}
            <button onClick={actions.ops.turnBackIntoPage}>turn back</button>
          </>
        )}
      </Harness>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'turn back' }))
    await screen.findByRole('heading', { name: 'Turn back into page?' })

    fireEvent.click(screen.getByTestId('confirm-turn-back'))
    expect(turnBackMutate).toHaveBeenCalledWith({ pageId: NODE.id }, expect.anything())
  })

  it('sends turn-into-collection through the shared mutation', async () => {
    render(
      <Harness>
        {(actions) => <button onClick={actions.ops.turnIntoCollection}>convert</button>}
      </Harness>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'convert' }))
    expect(convertMutate).toHaveBeenCalledWith({ pageId: NODE.id }, expect.anything())
  })

  it('runs performRename once the menu closes after startRename', async () => {
    const perform = vi.fn()
    let captured: ReturnType<typeof usePageMenuActions> | null = null

    render(
      <Harness performRename={perform}>
        {(actions) => {
          captured = actions
          return null
        }}
      </Harness>,
    )

    // Not chosen: closing does nothing.
    captured!.afterMenuClose(new Event('close'))
    expect(perform).not.toHaveBeenCalled()

    captured!.ops.startRename()
    const event = new Event('close')
    vi.spyOn(event, 'preventDefault')
    captured!.afterMenuClose(event)

    expect(perform).toHaveBeenCalledTimes(1)
    expect(event.preventDefault).toHaveBeenCalled() // focus must stay away from the trigger.
  })

  it('renders no dialogs while move, export and import stay closed', async () => {
    render(<Harness>{(actions) => actions.dialogs}</Harness>)

    expect(screen.queryByTestId('confirm-turn-back')).toBeNull() // dialog is closed.
  })
})
