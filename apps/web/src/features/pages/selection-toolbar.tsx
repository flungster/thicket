import {
  Bold,
  ChevronDown,
  Code,
  Italic,
  Link as LinkIcon,
  Strikethrough,
  type LucideIcon,
} from 'lucide-react'
import { BLOCK_ACTION_META, TEXT_ACTION_META } from '@thicket/editor'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu'
import { IconTip } from '../../components/ui/tooltip'
import { BLOCK_ICONS } from './block-menu'

/**
 * The selection toolbar (FE§8.4): the text marks, then Turn into — the
 * eleven block kinds of the FE§8.3 Turn into menu, drawn from the editor's
 * action lists so labels and order stay in `packages/editor`. Fixed above the
 * reported selection; mousedown is prevented so the text selection the
 * actions run on survives. The Link button opens the app's link dialog
 * (FE§8.4).
 */
const MARK_ICONS: Record<string, LucideIcon> = {
  bold: Bold,
  italic: Italic,
  strikethrough: Strikethrough,
  inlineCode: Code,
}

/** The block ids that are kinds, not whole-block operations. */
const NOT_KINDS = new Set(['duplicate', 'moveUp', 'moveDown', 'delete'])

const TURN_INTO_ITEMS = BLOCK_ACTION_META.filter((action) => !NOT_KINDS.has(action.id))

export function SelectionToolbar({
  rect,
  inTable = false,
  noCodeBlock = false,
  onRun,
  onLink,
}: {
  rect: DOMRect | null
  /** Inside a table cell the Turn into button is left out (R9-F03): turn
   * into declines there, and the table's own handles provide its menus. */
  inTable?: boolean
  /** Turn into Code block cannot run here, so it is left out (Q-044). */
  noCodeBlock?: boolean
  onRun: (actionId: string) => void
  onLink: () => void
}) {
  if (!rect) return null
  // Above the selection, or below it when the top edge has no room. The
  // translate keeps the clamp free of a measured width.
  const above = rect.top >= 56
  const left = Math.min(Math.max(rect.left + rect.width / 2, 130), window.innerWidth - 130)
  const style = above
    ? { left, bottom: `calc(100vh - ${rect.top}px + 6px)` }
    : { left, top: `${rect.bottom + 6}px` }
  return (
    <div
      data-testid="selection-toolbar"
      className="fixed z-50 flex -translate-x-1/2 items-center gap-0.5 rounded-control border border-border-strong bg-raised p-1 shadow-float"
      style={style}
    >
      {TEXT_ACTION_META.map((action) => {
        const Icon = MARK_ICONS[action.id]
        return (
          <IconTip key={action.id} label={action.label}>
            <button
              type="button"
              aria-label={action.label}
              onMouseDown={(event) => event.preventDefault()}
              className="rounded p-1.5 text-text hover:bg-bg-hover"
              onClick={() => onRun(action.id)}
            >
              {Icon ? <Icon className="size-4" aria-hidden="true" /> : null}
            </button>
          </IconTip>
        )
      })}
      <IconTip label="Link">
        <button
          type="button"
          aria-label="Link"
          onMouseDown={(event) => event.preventDefault()}
          className="rounded p-1.5 text-text hover:bg-bg-hover"
          onClick={onLink}
        >
          <LinkIcon className="size-4" aria-hidden="true" />
        </button>
      </IconTip>
      {!inTable && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <button
              type="button"
              onMouseDown={(event) => event.preventDefault()}
              className="flex items-center gap-1 rounded px-2 py-1.5 text-sm text-text hover:bg-bg-hover data-[state=open]:bg-bg-hover"
            >
              Turn into
              <ChevronDown className="size-3.5" aria-hidden="true" />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start">
            {TURN_INTO_ITEMS.filter((action) => !(noCodeBlock && action.id === 'codeBlock')).map(
              (action) => {
                const Icon = BLOCK_ICONS[action.id]
                return (
                  <DropdownMenuItem key={action.id} onSelect={() => onRun(action.id)}>
                    {Icon ? <Icon className="size-4 shrink-0" aria-hidden="true" /> : null}
                    {action.label}
                  </DropdownMenuItem>
                )
              },
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  )
}
