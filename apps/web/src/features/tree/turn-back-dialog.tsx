import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { useToast } from '../../components/ui/toast'
import { useTurnBackIntoPage } from '../collections/api'

/** Confirms undoing a page's collection conversion (FE§8.3): the schema and
 * views are removed, but its rows stay as subpages. */
export function TurnBackDialog({
  pageId,
  open,
  onClose,
}: {
  pageId: string
  open: boolean
  onClose: () => void
}) {
  const turnBack = useTurnBackIntoPage()
  const { toast } = useToast()

  return (
    <Dialog open={open} onOpenChange={(isOpen) => !isOpen && onClose()}>
      <DialogContent>
        <DialogTitle>Turn back into page?</DialogTitle>
        <DialogDescription>
          The schema and views are removed. The rows stay as subpages.
        </DialogDescription>
        <div className="mt-4 flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button
            variant="danger"
            data-testid="confirm-turn-back"
            onClick={() =>
              turnBack.mutate(
                { pageId },
                { onSuccess: onClose, onError: () => toast('Could not turn the page back') },
              )
            }
          >
            Turn back into page
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
