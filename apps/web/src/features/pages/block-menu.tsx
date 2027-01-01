import { Fragment } from 'react'
import {
  ArrowDown,
  ArrowUp,
  Code,
  Copy,
  Heading1,
  Heading2,
  Heading3,
  List,
  ListOrdered,
  ListTodo,
  MessageSquareDashed,
  Quote,
  Trash2,
  Type,
  ChevronsUpDown,
  type LucideIcon,
} from 'lucide-react'
import { BLOCK_ACTION_META } from '@thicket/editor'
import { ContextMenuItem, ContextMenuSeparator } from '../../components/ui/context-menu'
import { formatShortcut } from '../actions/shortcut'

/**
 * The Block menu (FE§8.3): drawn from the editor's block action list, so the
 * labels and order come from `packages/editor` and the app adds only the
 * icons. Separators sit before Duplicate and Delete.
 */
const ICONS: Record<string, LucideIcon> = {
  text: Type,
  heading1: Heading1,
  heading2: Heading2,
  heading3: Heading3,
  bulletList: List,
  orderedList: ListOrdered,
  taskList: ListTodo,
  quote: Quote,
  callout: MessageSquareDashed,
  toggle: ChevronsUpDown,
  codeBlock: Code,
  duplicate: Copy,
  moveUp: ArrowUp,
  moveDown: ArrowDown,
  delete: Trash2,
}

/** FE§8.3: a separator before these action ids. */
const SEPARATORS_BEFORE = new Set(['duplicate', 'delete'])

/** Icons for the block action ids, shared with the Turn into menu. */
export const BLOCK_ICONS = ICONS

export function BlockMenuItems({
  noCodeBlock = false,
  onRun,
}: {
  /** Turn into Code block cannot run here, so it is left out (Q-044). */
  noCodeBlock?: boolean
  onRun: (actionId: string) => void
}) {
  return (
    <>
      {BLOCK_ACTION_META.filter((action) => !(noCodeBlock && action.id === 'codeBlock')).map(
        (action) => {
          const Icon = ICONS[action.id]
          return (
            <Fragment key={action.id}>
              {SEPARATORS_BEFORE.has(action.id) && <ContextMenuSeparator />}
              <ContextMenuItem
                className={action.id === 'delete' ? 'text-danger' : undefined}
                onSelect={() => onRun(action.id)}
              >
                {Icon ? <Icon className="size-4 shrink-0" aria-hidden="true" /> : null}
                <span className="flex-1">{action.label}</span>
                {action.shortcut ? (
                  <span className="font-mono text-text-muted">
                    {formatShortcut(action.shortcut)}
                  </span>
                ) : null}
              </ContextMenuItem>
            </Fragment>
          )
        },
      )}
    </>
  )
}
