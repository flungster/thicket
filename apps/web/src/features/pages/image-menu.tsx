import { ActionMenuItems } from '../actions/action-menu-items'
import { IMAGE_ACTIONS, IMAGE_MENU, type ImageActionTarget } from '../actions/registry'
import { ContextMenuItem, ContextMenuSeparator } from '../../components/ui/context-menu'
import { useToast } from '../../components/ui/toast'

/**
 * The Image menu (FE§8.3): Open image, Download image, Copy link — Remove
 * image — drawn from IMAGE_ACTIONS and IMAGE_MENU in the app registry
 * (FE§8.1), so this component carries no labels or handlers of its own, only
 * the target: the image's src, the caller's rights and the host-side ops. Open
 * image is left out for a src the address rule rejects (FE§8.4); Remove image
 * is an edit, so it is left out without edit rights (FE§8.2).
 */
export function ImageMenuItems({
  src,
  canRemove,
  onRemove,
}: {
  src: string
  /** Users without edit rights see no edit action (FE§8.2). */
  canRemove: boolean
  onRemove: () => void
}) {
  const { toast } = useToast()
  // The download runs here, not in the registry: it needs this screen's toast.
  const download = () => {
    void (async () => {
      try {
        // R9-F21: an error response must not be saved as the image.
        const response = await fetch(src)
        if (!response.ok) throw new Error(`download failed: ${response.status}`)
        const blob = await response.blob()
        const url = URL.createObjectURL(blob)
        const anchor = document.createElement('a')
        anchor.href = url
        anchor.download = fileName(src)
        anchor.click()
        URL.revokeObjectURL(url)
      } catch {
        toast('Could not download the image')
      }
    })()
  }
  const target: ImageActionTarget = {
    src,
    canEdit: canRemove,
    ops: { notify: toast, downloadImage: download, removeImage: onRemove },
  }
  return (
    <ActionMenuItems
      list={IMAGE_MENU}
      target={target}
      actions={IMAGE_ACTIONS}
      item={ContextMenuItem}
      separator={ContextMenuSeparator}
    />
  )
}

/** The file name a Download image saves under: the last path segment. */
function fileName(src: string): string {
  const path = src.split(/[?#]/)[0]
  const name = path.slice(path.lastIndexOf('/') + 1)
  return name || 'image'
}
