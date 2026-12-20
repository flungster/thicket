import { Route, Routes } from 'react-router'
import { AppShell } from './components/layout/app-shell'
import { EditorTestRoute } from './routes/editor-test'
import { NotFound, Placeholder } from './routes/placeholder'

/** Route table per specs/frontend.md §2; screens are placeholders in M0. */
export function AppRoutes() {
  return (
    <Routes>
      <Route path="/setup" element={<Placeholder title="Setup" />} />
      <Route path="/login" element={<Placeholder title="Log in" />} />
      <Route path="/signup" element={<Placeholder title="Sign up" />} />
      <Route path="/__editor-test" element={<EditorTestRoute />} />

      <Route element={<AppShell />}>
        <Route path="/" element={<Placeholder title="Home" />} />
        <Route path="/s/:spaceSlug" element={<Placeholder title="Space" />} />
        <Route path="/p/:pageId" element={<Placeholder title="Page" />} />
        <Route path="/search" element={<Placeholder title="Search" />} />
        <Route path="/tags/:name" element={<Placeholder title="Tag" />} />
        <Route path="/trash" element={<Placeholder title="Trash" />} />
        <Route path="/settings/profile" element={<Placeholder title="Profile" />} />
        <Route path="/settings/general" element={<Placeholder title="General" />} />
        <Route path="/settings/users" element={<Placeholder title="Users" />} />
        <Route path="/settings/retention" element={<Placeholder title="Retention" />} />
        <Route path="/settings/backups" element={<Placeholder title="Backups" />} />
        <Route path="/system/status" element={<Placeholder title="System status" />} />
        <Route path="/system/tasks" element={<Placeholder title="Tasks" />} />
        <Route path="/system/logs" element={<Placeholder title="Logs" />} />
        <Route path="*" element={<NotFound />} />
      </Route>
    </Routes>
  )
}
