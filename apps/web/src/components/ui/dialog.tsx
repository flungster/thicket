import * as DialogPrimitive from '@radix-ui/react-dialog'
import { X } from 'lucide-react'
import type { ComponentProps } from 'react'
import { cn } from '../../lib/cn'

export const Dialog = DialogPrimitive.Root
export const DialogTrigger = DialogPrimitive.Trigger
export const DialogClose = DialogPrimitive.Close

export function DialogContent({
  className,
  children,
  ...props
}: ComponentProps<typeof DialogPrimitive.Content>) {
  return (
    <DialogPrimitive.Portal>
      <DialogPrimitive.Overlay className="fixed inset-0 bg-scrim" />
      <DialogPrimitive.Content
        className={cn(
          'fixed left-1/2 top-1/2 w-full max-w-md -translate-x-1/2 -translate-y-1/2',
          'rounded-dialog border border-border-strong bg-raised p-4 shadow-float',
          className,
        )}
        {...props}
      >
        {children}
        {/* Native title, not a Radix Tooltip: the tooltip's DismissableLayer
            outranks the dialog's while the close button holds focus (dialogs
            focus it on open), and it swallowed the first Escape so the dialog
            could no longer close in one press (mobile.spec shortcuts test). */}
        <DialogPrimitive.Close
          title="Close"
          className="absolute right-3 top-3 text-text-muted hover:text-text"
          aria-label="Close"
        >
          <X className="h-4 w-4" aria-hidden />
        </DialogPrimitive.Close>
      </DialogPrimitive.Content>
    </DialogPrimitive.Portal>
  )
}

export const DialogTitle = DialogPrimitive.Title
export const DialogDescription = DialogPrimitive.Description
