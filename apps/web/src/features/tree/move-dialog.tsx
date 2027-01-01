import { useState } from 'react'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { Input } from '../../components/ui/input'
import { PageIcon } from '../../components/page-icon'
import { useToast } from '../../components/ui/toast'
import type { components } from '../../api/schema'
import { useSuggest } from '../search/api'
import { useSpaces } from '../spaces/api'
import { useMovePage } from './api'

type PageSummary = components['schemas']['PageSummary']

/** "Move to" (FE§3): under another page, or to the top level of a space. */
export function MoveDialog({ node, onClose }: { node: PageSummary; onClose: () => void }) {
  const [query, setQuery] = useState('')
  const spaces = (useSpaces().data ?? []).filter((space) => space.myRole !== 'VIEWER')
  const { data: found } = useSuggest(query.trim())
  const movePage = useMovePage()
  const { toast } = useToast()

  const move = (spaceId: string, parentId: string | null) => {
    movePage.mutate(
      {
        id: node.id,
        spaceId: node.spaceId,
        fromParentId: node.parentId ?? undefined,
        toParentId: parentId ?? undefined,
        body: { spaceId, parentId },
      },
      { onError: () => toast('Could not move page') },
    )
    onClose()
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      {/* Events bubble through the portal to the tree row, which would drag. */}
      <DialogContent onPointerDown={(event) => event.stopPropagation()}>
        <DialogTitle>Move “{node.title || 'Untitled'}”</DialogTitle>
        <DialogDescription className="text-sm text-text-muted">
          Choose a page to move it under, or a space.
        </DialogDescription>
        <div className="mt-3 flex max-h-[60vh] flex-col items-start gap-1 overflow-y-auto">
          <Input
            aria-label="Find a page"
            placeholder="Find a page…"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
          />
          {query.trim() !== '' &&
            found
              ?.filter((page) => page.id !== node.id)
              .map((page) => (
                <Button
                  key={page.id}
                  variant="ghost"
                  className="justify-start"
                  onClick={() => move(page.spaceId, page.id)}
                >
                  <PageIcon icon={page.icon} isCollection={page.isCollection} />
                  {page.title || 'Untitled'}
                </Button>
              ))}
          {spaces.map((space) => (
            <Button key={space.id} variant="ghost" onClick={() => move(space.id, null)}>
              Top level of {space.name}
            </Button>
          ))}
        </div>
      </DialogContent>
    </Dialog>
  )
}
