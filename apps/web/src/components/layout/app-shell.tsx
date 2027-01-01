import { Outlet } from 'react-router'
import { BreadcrumbsProvider } from './breadcrumbs'
import { Sidebar } from './sidebar'
import { SidebarProvider } from './sidebar-context'
import { ShortcutsHelp } from './shortcuts-help'
import { TopBar } from './top-bar'
import { QuickSwitcher } from '../../features/search/components/quick-switcher'
import { useNewPageShortcut } from '../../features/pages/use-new-page-shortcut'

/** AppShell: collapsible sidebar + TopBar + canvas (specs/frontend.md §3). */
export function AppShell() {
  useNewPageShortcut()
  return (
    <SidebarProvider>
      <BreadcrumbsProvider>
        {/* FE§3.1: the frame sits on bg-subtle; the content is an inset sheet
            with border and rounded corners. Below 768 px the sheet has no
            inset, border or radius. */}
        <div className="flex h-screen bg-bg-subtle">
          <Sidebar />
          <div className="flex min-w-0 flex-1 flex-col overflow-hidden bg-bg md:m-2 md:rounded-surface md:border md:border-border">
            <TopBar />
            <main className="min-w-0 flex-1 overflow-y-auto">
              <Outlet />
            </main>
          </div>
        </div>
        <QuickSwitcher />
        <ShortcutsHelp />
      </BreadcrumbsProvider>
    </SidebarProvider>
  )
}
