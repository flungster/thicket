import { normalizeLinkAddress } from '@thicket/editor'
import { Copy, Download, ExternalLink, Trash2 } from 'lucide-react'
import { ContextMenuItem, ContextMenuSeparator } from '../../components/ui/context-menu'
import { copyToClipboard } from '../../lib/clipboard'
import { useToast } from '../../components/ui/toast'

/**
 * The Image menu (FE§8.3): Open image, Download image, Copy link — Remove
 * image. Open image is left out for a src the address rule rejects (FE§8.4)
 * and opens in a new tab without an opener handle; Remove image is an edit,
 * so the screen only renders it for a user with edit rights (FE§8.2).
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
  const open = () => window.open(src, '_blank', 'noopener,noreferrer')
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
  const copy = () => {
    let absolute = src
    try {
      absolute = new URL(src, window.location.origin).href
    } catch {
      // A src new URL cannot parse: copy it as it is.
    }
    // Modern API with an execCommand fallback for plain-HTTP instances (R5-F25).
    void copyToClipboard(absolute).then((copied) => {
      if (!copied) toast('Could not copy the image link')
    })
  }
  return (
    <>
      {normalizeLinkAddress(src) !== null && (
        <ContextMenuItem onSelect={open}>
          <ExternalLink className="size-4 shrink-0" aria-hidden="true" />
          Open image
        </ContextMenuItem>
      )}
      <ContextMenuItem onSelect={download}>
        <Download className="size-4 shrink-0" aria-hidden="true" />
        Download image
      </ContextMenuItem>
      <ContextMenuItem onSelect={copy}>
        <Copy className="size-4 shrink-0" aria-hidden="true" />
        Copy link
      </ContextMenuItem>
      {canRemove && (
        <>
          <ContextMenuSeparator />
          <ContextMenuItem onSelect={onRemove}>
            <Trash2 className="size-4 shrink-0" aria-hidden="true" />
            Remove image
          </ContextMenuItem>
        </>
      )}
    </>
  )
}

/** The file name a Download image saves under: the last path segment. */
function fileName(src: string): string {
  const path = src.split(/[?#]/)[0]
  const name = path.slice(path.lastIndexOf('/') + 1)
  return name || 'image'
}
