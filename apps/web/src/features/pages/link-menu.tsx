import { ActionMenuItems } from '../actions/action-menu-items'
import { LINK_ACTIONS, LINK_MENU, type LinkActionTarget } from '../actions/registry'
import { ContextMenuItem, ContextMenuSeparator } from '../../components/ui/context-menu'
import { useToast } from '../../components/ui/toast'

/**
 * The Link menu (FE§8.3): Open link, Edit link, Copy link, Remove link —
 * drawn from LINK_ACTIONS and LINK_MENU in the app registry (FE§8.1), so
 * this component carries no labels or handlers of its own, only the target:
 * the link's address, the caller's rights and the host-side ops. Open link is
 * left out for an address the dialog would reject (FE§8.4); viewers see no
 * edit actions, so Edit link and Remove link are left out (R9-F08).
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
  const target: LinkActionTarget = {
    href,
    canEdit,
    ops: { notify: toast, editLink: onEdit, removeLink: onRemove },
  }
  return (
    <ActionMenuItems
      list={LINK_MENU}
      target={target}
      actions={LINK_ACTIONS}
      item={ContextMenuItem}
      separator={ContextMenuSeparator}
    />
  )
}
