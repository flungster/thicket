import { normalizeLinkAddress } from '@thicket/editor'
import { Copy, ExternalLink, Pencil, Trash2 } from 'lucide-react'
import { ContextMenuItem } from '../../components/ui/context-menu'
import { copyToClipboard } from '../../lib/clipboard'
import { useToast } from '../../components/ui/toast'

/**
 * The Link menu (FE§8.3): Open link, Edit link, Copy link, Remove link.
 * Open link is left out for an address the dialog would reject (FE§8.4),
 * and opens in a new tab without an opener handle. Viewers still get the
 * menu (R9-F08): Open link and Copy link are not edit actions, so Edit
 * link and Remove link are left out without edit rights.
 */
export function LinkMenuItems({
  href,
  canEdit = false,
  onEdit,
  onRemove,
}: {
  href: string
  /** Without edit rights the menu shows Open link and Copy link only. */
  canEdit?: boolean
  onEdit: () => void
  onRemove: () => void
}) {
  const { toast } = useToast()
  const open = () => window.open(href, '_blank', 'noopener,noreferrer')
  // Modern API with an execCommand fallback for plain-HTTP instances (R5-F25).
  const copy = () => {
    void copyToClipboard(href).then((copied) => {
      if (!copied) toast('Could not copy the link')
    })
  }
  return (
    <>
      {normalizeLinkAddress(href) !== null && (
        <ContextMenuItem onSelect={open}>
          <ExternalLink className="size-4 shrink-0" aria-hidden="true" />
          Open link
        </ContextMenuItem>
      )}
      {canEdit && (
        <ContextMenuItem onSelect={onEdit}>
          <Pencil className="size-4 shrink-0" aria-hidden="true" />
          Edit link
        </ContextMenuItem>
      )}
      <ContextMenuItem onSelect={copy}>
        <Copy className="size-4 shrink-0" aria-hidden="true" />
        Copy link
      </ContextMenuItem>
      {canEdit && (
        <ContextMenuItem onSelect={onRemove}>
          <Trash2 className="size-4 shrink-0" aria-hidden="true" />
          Remove link
        </ContextMenuItem>
      )}
    </>
  )
}
