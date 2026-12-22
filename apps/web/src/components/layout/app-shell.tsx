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
        <div className="flex h-screen">
          <Sidebar />
          <div className="flex min-w-0 flex-1 flex-col">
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
