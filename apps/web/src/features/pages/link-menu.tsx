import { normalizeLinkAddress } from '@thicket/editor'
import { ContextMenuItem } from '../../components/ui/context-menu'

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
  const open = () => window.open(href, '_blank', 'noopener,noreferrer')
  const copy = () => {
    void navigator.clipboard.writeText(href)
  }
  return (
    <>
      {normalizeLinkAddress(href) !== null && (
        <ContextMenuItem onSelect={open}>Open link</ContextMenuItem>
      )}
      {canEdit && <ContextMenuItem onSelect={onEdit}>Edit link</ContextMenuItem>}
      <ContextMenuItem onSelect={copy}>Copy link</ContextMenuItem>
      {canEdit && <ContextMenuItem onSelect={onRemove}>Remove link</ContextMenuItem>}
    </>
  )
}
