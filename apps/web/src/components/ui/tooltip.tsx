import * as TooltipPrimitive from '@radix-ui/react-tooltip'
import type { ComponentProps, ReactNode } from 'react'
import { cn } from '../../lib/cn'

export function TooltipProvider({ children }: { children: ReactNode }) {
  return <TooltipPrimitive.Provider delayDuration={300}>{children}</TooltipPrimitive.Provider>
}

/** Self-providing Root: nesting a provider inside the app-level one is
 * harmless, and it keeps unit tests from having to render the provider. */
export function Tooltip(props: ComponentProps<typeof TooltipPrimitive.Root>) {
  return (
    <TooltipPrimitive.Provider delayDuration={300}>
      <TooltipPrimitive.Root {...props} />
    </TooltipPrimitive.Provider>
  )
}
export const TooltipTrigger = TooltipPrimitive.Trigger

/** Wraps an icon-only button in a tooltip shown on hover and keyboard focus
 * (polish.md story 26). The label repeats the button's aria-label. */
export function IconTip({
  label,
  side,
  children,
}: {
  label: string
  side?: ComponentProps<typeof TooltipContent>['side']
  children: ReactNode
}) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent side={side}>{label}</TooltipContent>
    </Tooltip>
  )
}

export function TooltipContent({
  className,
  sideOffset = 4,
  ...props
}: ComponentProps<typeof TooltipPrimitive.Content>) {
  return (
    <TooltipPrimitive.Portal>
      <TooltipPrimitive.Content
        sideOffset={sideOffset}
        className={cn(
          'z-50 rounded-control border border-border-strong bg-raised px-2 py-1 text-xs text-text shadow-float',
          className,
        )}
        {...props}
      />
    </TooltipPrimitive.Portal>
  )
}
