import * as ToastPrimitive from '@radix-ui/react-toast'
import {
  createContext,
  useCallback,
  useContext,
  useMemo,
  useState,
  type ComponentProps,
  type ReactNode,
} from 'react'
import { cn } from '../../lib/cn'

interface ToastMessage {
  id: number
  title: string
  description?: string
  /** An optional action button, e.g. Undo (FE§8.5); such toasts last 10s. */
  action?: { label: string; onAction: () => void }
}

interface ToastApi {
  toast: (title: string, description?: string, action?: ToastMessage['action']) => void
}

const ToastContext = createContext<ToastApi>({ toast: () => {} })

/** useToast exposes `toast(title, description?, action?)` to any component. */
export function useToast(): ToastApi {
  return useContext(ToastContext)
}

/** ToastProvider hosts the viewport; wrap the app once (main.tsx). */
export function ToastProvider({ children }: { children: ReactNode }) {
  const [messages, setMessages] = useState<ToastMessage[]>([])

  const toast = useCallback(
    (title: string, description?: string, action?: ToastMessage['action']) => {
      setMessages((prev) => [...prev, { id: Date.now() + prev.length, title, description, action }])
    },
    [],
  )

  const api = useMemo(() => ({ toast }), [toast])

  return (
    <ToastContext.Provider value={api}>
      <ToastPrimitive.Provider swipeDirection="right" duration={5000}>
        {children}
        {messages.map((m) => (
          <ToastPrimitive.Root
            key={m.id}
            duration={m.action ? 10_000 : 5000}
            onOpenChange={(open) => {
              if (!open) setMessages((prev) => prev.filter((x) => x.id !== m.id))
            }}
            className={cn(
              'rounded-menu border border-border-strong bg-raised px-3 py-2 text-sm text-text shadow-float',
            )}
          >
            <div className="flex items-center gap-3">
              <div>
                <ToastPrimitive.Title className="font-medium">{m.title}</ToastPrimitive.Title>
                {m.description && (
                  <ToastPrimitive.Description className="text-text-muted">
                    {m.description}
                  </ToastPrimitive.Description>
                )}
              </div>
              {m.action && (
                <ToastPrimitive.Action
                  altText={m.action.label}
                  className="rounded-control border border-border px-2 py-1 text-xs hover:text-text"
                  onClick={m.action.onAction}
                >
                  {m.action.label}
                </ToastPrimitive.Action>
              )}
            </div>
          </ToastPrimitive.Root>
        ))}
        <ToastPrimitive.Viewport className="fixed bottom-4 right-4 flex flex-col gap-2" />
      </ToastPrimitive.Provider>
    </ToastContext.Provider>
  )
}

export type ToastContentProps = ComponentProps<typeof ToastPrimitive.Description>
