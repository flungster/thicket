import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import type { components } from '../../api/schema'

/**
 * The maintenance poll (specs/api.md §2.11 step 2): while the maintenance
 * signal is on, poll GET /maintenance and call `onDone` once the restore
 * committed and the endpoint answers `active: false`. A failed fetch means
 * the server is mid-swap; keep polling.
 */
export function useMaintenancePolling(active: boolean, onDone: () => void): void {
  useEffect(() => {
    if (!active) return
    let stopped = false
    const poll = async () => {
      try {
        const { data } = await api.GET('/maintenance')
        if (stopped) return
        if (data && !data.active) {
          onDone()
          return
        }
      } catch {
        // Server not answering yet: try again.
      }
      if (!stopped) window.setTimeout(poll, 2_000)
    }
    void poll()
    return () => {
      stopped = true
    }
  }, [active, onDone])
}

// --- System pages (specs/api.md §2.11, M7-T02c) ---

export type SystemStatus = components['schemas']['SystemStatus']
export type SystemJobList = components['schemas']['SystemJobList']
export type SystemLogList = components['schemas']['SystemLogList']
export type SystemUpdate = components['schemas']['SystemUpdate']

/** useSystemStatus polls the instance status; the page refetches on demand. */
export function useSystemStatus() {
  return useQuery({
    queryKey: queryKeys.systemStatus,
    queryFn: () => unwrap<SystemStatus>(api.GET('/system/status')),
    staleTime: 10_000,
  })
}

/** useSystemJobs lists one page of jobs, newest first (read only). */
export function useSystemJobs(params: { status?: string; kind?: string; cursor?: string }) {
  return useQuery({
    queryKey: queryKeys.systemJobs(params),
    queryFn: () =>
      unwrap<SystemJobList>(
        api.GET('/system/jobs', {
          params: {
            query: {
              status: params.status,
              kind: params.kind,
              cursor: params.cursor,
              limit: 50,
            },
          },
        }),
      ),
  })
}

/** useSystemLogs serves the buffered lines at a level and above. */
export function useSystemLogs(level: string) {
  return useQuery({
    queryKey: queryKeys.systemLogs(level),
    queryFn: () =>
      unwrap<SystemLogList>(
        api.GET('/system/logs', { params: { query: { level: level || undefined } } }),
      ),
  })
}

/** useSystemUpdate is the cached GitHub releases check (API§2.11). */
export function useSystemUpdate() {
  return useQuery({
    queryKey: queryKeys.systemUpdate,
    queryFn: () => unwrap<SystemUpdate>(api.GET('/system/update')),
    staleTime: 60 * 60 * 1000,
  })
}

/**
 * compareVersions orders "1.2.3" style versions numerically, ignoring a
 * leading "v" and a pre-release suffix: the client-side half of the update
 * notice (FE§2: dismissible per version). Negative, zero or positive as
 * a < b, a = b or a > b.
 */
export function compareVersions(a: string, b: string): number {
  const parts = (v: string) =>
    v
      .replace(/^v/, '')
      .split('-')[0]!
      .split('.')
      .map((n) => Number.parseInt(n, 10) || 0)
  const [x, y] = [parts(a), parts(b)]
  for (let i = 0; i < 3; i += 1) {
    const diff = (x[i] ?? 0) - (y[i] ?? 0)
    if (diff !== 0) return diff
  }
  return 0
}

const DISMISS_KEY = 'thicket.update-dismissed'

/** dismissedUpdate remembers the version whose notice was dismissed. */
export function dismissedUpdate(): string | null {
  try {
    return window.localStorage.getItem(DISMISS_KEY)
  } catch {
    return null
  }
}

/** dismissUpdate records the version so its notice stays gone. */
export function dismissUpdate(version: string): void {
  try {
    window.localStorage.setItem(DISMISS_KEY, version)
  } catch {
    // Private mode: the notice simply shows again.
  }
}
