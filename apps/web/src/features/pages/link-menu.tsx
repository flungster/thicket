import { normalizeLinkAddress } from '@thicket/editor'
import { ContextMenuItem } from '../../components/ui/context-menu'

/**
 * The Link menu (FE§8.3): Open link, Edit link, Copy link, Remove link.
 * Open link is left out for an address the dialog would reject (FE§8.4),
 * and opens in a new tab without an opener handle. The menu only opens on a
 * link when the user can edit, so no edit action needs hiding here.
 */
export function LinkMenuItems({
  href,
  onEdit,
  onRemove,
}: {
  href: string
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
      <ContextMenuItem onSelect={onEdit}>Edit link</ContextMenuItem>
      <ContextMenuItem onSelect={copy}>Copy link</ContextMenuItem>
      <ContextMenuItem onSelect={onRemove}>Remove link</ContextMenuItem>
    </>
  )
}
