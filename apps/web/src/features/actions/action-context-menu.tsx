import { useRef, useState, type ReactNode } from 'react'
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
} from '../../components/ui/context-menu'
import { ActionMenuItems } from './action-menu-items'
import { resolveMenu, type Action, type MenuList } from './registry'

/**
 * ActionContextMenu wraps any element so the menu of one action list opens on
 * it (FE§8.2): right click and long press via the Radix trigger, Shift+F10
 * from the keyboard, while Shift+right-click keeps the browser's own menu.
 * A menu with nothing in it never opens.
 */
export function ActionContextMenu<T extends { canEdit: boolean }, A extends Action<T> = Action<T>>({
  list,
  target,
  actions,
  children,
  onAfterClose,
  triggerClassName = 'block',
}: {
  list: MenuList
  target: T
  actions: Record<string, A>
  children: ReactNode
  /** Runs when the menu closes, before focus returns (e.g. start rename). */
  onAfterClose?: (event: Event) => void
  triggerClassName?: string
}) {
  const [open, setOpen] = useState(false)
  const triggerRef = useRef<HTMLSpanElement>(null)
  const empty = resolveMenu(list, target, actions).length === 0

  return (
    <div
      className="contents"
      onContextMenuCapture={(event) => {
        // Shift+right-click must reach the browser's menu, so the event must
        // not get to the trigger's own handler.
        if (event.shiftKey) event.stopPropagation()
      }}
      onKeyDownCapture={(event) => {
        // Shift+F10 sets shiftKey too; FE§8.2 wants the app menu here, so
        // replay a contextmenu at the focused element.
        if (event.key !== 'F10' || !event.shiftKey) return
        event.preventDefault()
        const anchor = event.target instanceof HTMLElement ? event.target : event.currentTarget
        const rect = anchor.getBoundingClientRect()
        triggerRef.current?.dispatchEvent(
          new MouseEvent('contextmenu', {
            bubbles: true,
            cancelable: true,
            clientX: rect.left,
            clientY: rect.bottom,
          }),
        )
      }}
    >
      {/* modal={false} (R9-F01): a modal menu saves and restores the body's
          pointer-events in its own Radix scope; opening a dialog from an item
          corrupts that restore and left the app frozen until reload. Without
          modal, the menu never touches body pointer-events and items run at once. */}
      <ContextMenu open={open} onOpenChange={setOpen} modal={false}>
        <ContextMenuTrigger ref={triggerRef} className={triggerClassName} disabled={empty}>
          {children}
        </ContextMenuTrigger>
        {!empty && (
          <ContextMenuContent onCloseAutoFocus={onAfterClose}>
            <ActionMenuItems
              list={list}
              target={target}
              actions={actions}
              item={ContextMenuItem}
              separator={ContextMenuSeparator}
            />
          </ContextMenuContent>
        )}
      </ContextMenu>
    </div>
  )
}
