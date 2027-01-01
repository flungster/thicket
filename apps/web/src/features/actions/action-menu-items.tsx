import type { ComponentType, ReactNode } from 'react'
import { cn } from '../../lib/cn'
import { resolveMenu, type Action, type MenuList } from './registry'
import { formatShortcut } from './shortcut'

/** The props ActionMenuItems passes to each menu item it renders. */
interface ActionMenuItemProps {
  className?: string
  onSelect?: () => void
  children?: ReactNode
}

/**
 * Renders menu entries from a list of action ids (FE§8.1): both the `⋯`
 * dropdown and the right-click menu pass their Radix item components here,
 * so one menu definition serves every kind of menu.
 */
export function ActionMenuItems<T extends { canEdit: boolean }, A extends Action<T> = Action<T>>({
  list,
  target,
  actions,
  item: Item,
  separator: Separator,
}: {
  list: MenuList
  target: T
  actions: Record<string, A>
  item: ComponentType<ActionMenuItemProps>
  separator: ComponentType
}) {
  return (
    <>
      {resolveMenu(list, target, actions).map((entry, index) =>
        entry.kind === 'separator' ? (
          <Separator key={`separator-${index}`} />
        ) : (
          <Item
            key={entry.action.id}
            className={cn(entry.action.danger && 'text-danger')}
            onSelect={() => entry.action.run(target)}
          >
            <entry.action.icon className="h-4 w-4 shrink-0" aria-hidden />
            <span className="flex-1">{entry.action.label}</span>
            {entry.action.shortcut && (
              <span className="font-mono text-text-muted">
                {formatShortcut(entry.action.shortcut)}
              </span>
            )}
          </Item>
        ),
      )}
    </>
  )
}
