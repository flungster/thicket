import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'

interface SidebarApi {
  open: boolean
  toggle: () => void
}

const SidebarContext = createContext<SidebarApi>({ open: true, toggle: () => {} })

/** SidebarProvider holds the collapsible-sidebar UI state (specs/frontend.md §1). */
export function SidebarProvider({ children }: { children: ReactNode }) {
  // Mobile (< 768 px) starts with the off-canvas drawer closed; desktop
  // starts expanded (FE§3).
  const [open, setOpen] = useState(() =>
    typeof window.matchMedia === 'function'
      ? window.matchMedia('(min-width: 768px)').matches
      : true,
  )
  const toggle = useCallback(() => setOpen((o) => !o), [])

  // ⌘/Ctrl \ (frontend.md §5).
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || event.altKey || event.key !== '\\') return
      event.preventDefault()
      setOpen((o) => !o)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])
  // Stable identity between state changes: a fresh value object re-renders
  // every consumer, which on a mounted tree amplifies each update into a
  // cascade of scheduled renders.
  const value = useMemo(() => ({ open, toggle }), [open, toggle])
  return <SidebarContext.Provider value={value}>{children}</SidebarContext.Provider>
}

export function useSidebar(): SidebarApi {
  return useContext(SidebarContext)
}
