import { useEffect, useRef } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useLocation, useNavigate } from 'react-router'
import type { components } from '../../api/schema'
import { queryKeys } from '../../api/query-key'
import { useSpaces } from '../spaces/api'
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
