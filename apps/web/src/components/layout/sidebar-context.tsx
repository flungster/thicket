import { createContext, useContext, useState, type ReactNode } from 'react'

interface SidebarApi {
  open: boolean
  toggle: () => void
}

const SidebarContext = createContext<SidebarApi>({ open: true, toggle: () => {} })

/** SidebarProvider holds the collapsible-sidebar UI state (specs/frontend.md §1). */
export function SidebarProvider({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState(true)
  const toggle = () => setOpen((o) => !o)
  return <SidebarContext.Provider value={{ open, toggle }}>{children}</SidebarContext.Provider>
}

export function useSidebar(): SidebarApi {
  return useContext(SidebarContext)
}
