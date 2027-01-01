import { lazy, Suspense } from 'react'
import { Route, Routes } from 'react-router'
import { AppShell } from './components/layout/app-shell'
import { AuthGuard } from './features/auth/guard'
import { LoginPage } from './features/auth/pages/login-page'
import { ProfilePage } from './features/auth/pages/profile-page'
import { SignupPage } from './features/auth/pages/signup-page'
import { SetupPage } from './features/setup/pages/setup-page'
import { HomeRedirect } from './features/spaces/home-redirect'
import { SpacePage } from './features/spaces/space-page'
import { NotFound } from './routes/placeholder'

// The editor, page screen and trash are code-split so the shell does not
// pay for them.
const EditorTestRoute = lazy(() => import('./routes/editor-test'))
const PageScreen = lazy(() =>
  import('./features/pages/page-screen').then((m) => ({ default: m.PageScreen })),
)
const SearchPage = lazy(() =>
  import('./features/search/pages/search-page').then((m) => ({ default: m.SearchPage })),
)
const TagPage = lazy(() => import('./features/tags/tag-page').then((m) => ({ default: m.TagPage })))
const TrashPage = lazy(() =>
  import('./features/trash/trash-page').then((m) => ({ default: m.TrashPage })),
)
const GeneralSettingsPage = lazy(() =>
  import('./features/settings/general-page').then((m) => ({ default: m.GeneralPage })),
)
const RetentionSettingsPage = lazy(() =>
  import('./features/settings/retention-page').then((m) => ({ default: m.RetentionPage })),
)
const BackupsSettingsPage = lazy(() =>
  import('./features/settings/backups-page').then((m) => ({ default: m.BackupsPage })),
)
const SystemSettingsPage = lazy(() =>
  import('./features/settings/system-page').then((m) => ({ default: m.SystemPage })),
)
const UsersSettingsPage = lazy(() =>
  import('./features/users/users-page').then((m) => ({ default: m.UsersPage })),
)
const TagsSettingsPage = lazy(() =>
  import('./features/tags/tags-settings-page').then((m) => ({ default: m.TagsSettingsPage })),
)
const SystemStatusPage = lazy(() =>
  import('./features/system/status-page').then((m) => ({ default: m.StatusPage })),
)
const SystemTasksPage = lazy(() =>
  import('./features/system/tasks-page').then((m) => ({ default: m.TasksPage })),
)
const SystemLogsPage = lazy(() =>
  import('./features/system/logs-page').then((m) => ({ default: m.LogsPage })),
)

/** Route table per specs/frontend.md §2; screens are placeholders until their task. */
export function AppRoutes() {
  return (
    <Routes>
      <Route path="/setup" element={<SetupPage />} />
      <Route path="/login" element={<LoginPage />} />
      <Route path="/signup" element={<SignupPage />} />
      <Route
        path="/__editor-test"
        element={
          <Suspense fallback={null}>
            <EditorTestRoute />
          </Suspense>
        }
      />

      <Route element={<AuthGuard />}>
        <Route element={<AppShell />}>
          <Route path="/" element={<HomeRedirect />} />
          <Route path="/s/:spaceSlug" element={<SpacePage />} />
          <Route
            path="/p/:pageId"
            element={
              <Suspense fallback={null}>
                <PageScreen />
              </Suspense>
            }
          />
          <Route
            path="/search"
            element={
              <Suspense fallback={null}>
                <SearchPage />
              </Suspense>
            }
          />
          <Route
            path="/tags/:name"
            element={
              <Suspense fallback={null}>
                <TagPage />
              </Suspense>
            }
          />
          <Route
            path="/trash"
            element={
              <Suspense fallback={null}>
                <TrashPage />
              </Suspense>
            }
          />
          <Route path="/settings/profile" element={<ProfilePage />} />
          <Route
            path="/settings/general"
            element={
              <Suspense fallback={null}>
                <GeneralSettingsPage />
              </Suspense>
            }
          />
          <Route
            path="/settings/users"
            element={
              <Suspense fallback={null}>
                <UsersSettingsPage />
              </Suspense>
            }
          />
          <Route
            path="/settings/tags"
            element={
              <Suspense fallback={null}>
                <TagsSettingsPage />
              </Suspense>
            }
          />
          <Route
            path="/settings/retention"
            element={
              <Suspense fallback={null}>
                <RetentionSettingsPage />
              </Suspense>
            }
          />
          <Route
            path="/settings/backups"
            element={
              <Suspense fallback={null}>
                <BackupsSettingsPage />
              </Suspense>
            }
          />
          <Route
            path="/settings/system"
            element={
              <Suspense fallback={null}>
                <SystemSettingsPage />
              </Suspense>
            }
          />
          <Route
            path="/system/status"
            element={
              <Suspense fallback={null}>
                <SystemStatusPage />
              </Suspense>
            }
          />
          <Route
            path="/system/tasks"
            element={
              <Suspense fallback={null}>
                <SystemTasksPage />
              </Suspense>
            }
          />
          <Route
            path="/system/logs"
            element={
              <Suspense fallback={null}>
                <SystemLogsPage />
              </Suspense>
            }
          />
          <Route path="*" element={<NotFound />} />
        </Route>
      </Route>
    </Routes>
  )
}
