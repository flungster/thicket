import { useEffect, useRef } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useLocation, useNavigate } from 'react-router'
import type { components } from '../../api/schema'
import { queryKeys } from '../../api/query-key'
import { useSpaces } from '../spaces/api'
import { useMe } from '../auth/api'
import { useCreatePage } from '../tree/api'
import { useToast } from '../../components/ui/toast'

/**
 * ⌘/Ctrl N (frontend.md §5): a new page beside the current one, else at the
 * root of the current space, else of the first space. Some browsers keep
 * Ctrl+N for themselves and never deliver it to the page.
 */
export function useNewPageShortcut() {
  const location = useLocation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { data: spaces } = useSpaces()
  const createPage = useCreatePage()
  const { toast } = useToast()

  const create = () => {
    const pageId = location.pathname.match(/^\/p\/([^/]+)/)?.[1]
    const page = pageId
      ? queryClient.getQueryData<components['schemas']['Page']>(queryKeys.page(pageId))
      : undefined
    const slug = location.pathname.match(/^\/s\/([^/]+)/)?.[1]
    const spaceId = page?.spaceId ?? (spaces?.find((s) => s.slug === slug) ?? spaces?.[0])?.id
    if (!spaceId) return
    createPage.mutate(
      { spaceId, parentId: page?.parentId ?? null, title: 'Untitled' },
      {
        onSuccess: (created) => navigate(`/p/${created.id}`),
        onError: () => toast('Could not create page'),
      },
    )
  }
  const createRef = useRef(create)
  createRef.current = create

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || event.altKey || event.shiftKey) return
      if (event.key !== 'n' && event.key !== 'N') return
      event.preventDefault()
      createRef.current()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])
}

/** Whether the user may create pages in a space (API§1.6: admins edit all). */
function spaceEditable(space: components['schemas']['Space'], isAdmin: boolean): boolean {
  return space.myRole !== 'VIEWER' || isAdmin
}

/**
 * The sidebar's New page button (FE§3.1): a root page in the current space —
 * the `/s/` route or the open page's space — else in the first space the user
 * can edit. `canCreate` is false while loading and when no editable space
 * exists, and the button hides itself then. ⌘N above keeps its own
 * sibling-first logic and its own last-resort space.
 *
 * `createRoot(onSettled)` takes an optional callback that runs once the page
 * is created or the request fails; the drawer passes its close through here
 * so it does not unmount the button mid-flight.
 */
export function useNewPageAction() {
  const location = useLocation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { data: spaces, isLoading: spacesLoading } = useSpaces()
  const { data: me, isLoading: meLoading } = useMe()
  const createPage = useCreatePage()
  const { toast } = useToast()

  const isAdmin = me?.role === 'ADMIN'
  const pageId = location.pathname.match(/^\/p\/([^/]+)/)?.[1]
  const openPage = pageId
    ? queryClient.getQueryData<components['schemas']['Page']>(queryKeys.page(pageId))
    : undefined
  const slug = location.pathname.match(/^\/s\/([^/]+)/)?.[1]
  const routeSpaceId = slug ? spaces?.find((space) => space.slug === slug)?.id : openPage?.spaceId
  const target =
    spaces?.find((space) => space.id === routeSpaceId && spaceEditable(space, isAdmin)) ??
    spaces?.find((space) => spaceEditable(space, isAdmin))

  // onSettled runs while the caller is still mounted — the drawer's close
  // lives there, because unmounting the sidebar would drop the mutation's
  // callbacks and lose the navigation.
  const createRoot = (onSettled?: () => void) => {
    if (!target) return
    createPage.mutate(
      { spaceId: target.id, parentId: null, title: 'Untitled' },
      {
        onSuccess: (created) => {
          onSettled?.()
          navigate(`/p/${created.id}`)
        },
        onError: () => {
          onSettled?.()
          toast('Could not create page')
        },
      },
    )
  }

  return {
    canCreate: !spacesLoading && !meLoading && target !== undefined,
    createRoot,
  }
}
