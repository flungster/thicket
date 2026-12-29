import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import type { components } from '../../api/schema'

/**
 * Settings hooks (M3-T07c): the admin settings map and its update mutation
 * (API§2.7). Values are the raw JSON scalars of SettingsMap.
 */

export type SettingsMap = Record<string, unknown>

export function useSettings() {
  return useQuery({
    queryKey: queryKeys.settings,
    queryFn: () => unwrap<SettingsMap>(api.GET('/settings')),
    staleTime: 30_000,
  })
}

export function useUpdateSettings() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (values: SettingsMap) =>
      unwrap<SettingsMap>(api.PATCH('/settings', { body: values })),
    onSuccess: () => {
      // GET /me carries the workspace name.
      void queryClient.invalidateQueries({ queryKey: queryKeys.me })
      return queryClient.invalidateQueries({ queryKey: queryKeys.settings })
    },
  })
}

/** The text to show when saving settings fails: the field reasons, if any. */
export function saveErrorMessage(err: unknown): string {
  if (!(err instanceof ApiError)) return 'Could not save.'
  const fields = err.details?.fields as Record<string, string> | undefined
  return fields ? Object.values(fields).join('. ') : err.message
}

// --- Backups (specs/api.md §2.11, M7-T01f) ---

export type Backup = components['schemas']['Backup']
export type BackupList = components['schemas']['BackupList']

/** useBackups lists the archives, newest first, with the last restore. */
export function useBackups() {
  return useQuery({
    queryKey: queryKeys.backups,
    queryFn: () => unwrap<BackupList>(api.GET('/backups')),
  })
}

/** useCreateBackup enqueues the manual BACKUP job behind "Back up now". */
export function useCreateBackup() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/backups')),
    // The archive appears once the job runs; the page polls the listing.
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.backups })
    },
  })
}

/** useUploadBackup stores an uploaded archive as MANUAL. */
export function useUploadBackup() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (file: File) => {
      const form = new FormData()
      form.append('file', file)
      return unwrap<Backup>(
        api.POST('/backups/upload', {
          // FormData holds the multipart fields; openapi-fetch sends it untouched.
          body: form as never,
        }),
      )
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.backups })
    },
  })
}

/** useDeleteBackup removes one archive. */
export function useDeleteBackup() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (name: string) =>
      unwrap(api.DELETE('/backups/{name}', { params: { path: { name } } })),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.backups })
    },
  })
}

/** useRestoreBackup starts the restore; the 202 has no body. */
export function useRestoreBackup() {
  return useMutation({
    mutationFn: (input: { name: string; confirm: string }) =>
      unwrap(
        api.POST('/backups/{name}/restore', {
          params: { path: { name: input.name } },
          body: { confirm: input.confirm },
        }),
      ),
  })
}

/**
 * downloadBackup saves the archive; the name comes from the
 * Content-Disposition header, like the export download.
 */
export async function downloadBackup(name: string): Promise<void> {
  const result = await api.GET('/backups/{name}/download', {
    params: { path: { name } },
    parseAs: 'blob',
  })
  if (!result.response.ok) {
    throw new Error(`backup download failed: ${result.response.status}`)
  }
  const blob = result.data as Blob // present: the response is ok.
  const disposition = result.response.headers.get('Content-Disposition') ?? ''
  const named = /filename="([^"]+)"/.exec(disposition)
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = named?.[1] ?? name
  link.click()
  URL.revokeObjectURL(url)
}

/** The date column: local date and time, short. */
export function formatBackupDate(iso: string): string {
  const d = new Date(iso)
  return d.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

/** The size column: B, KiB or MiB. */
export function formatBackupSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KiB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MiB`
}

// --- Last purge run (Q-015, M7-T03) ---

/** The latest PURGE job's result: finishedAt plus per-table row counts. */
export interface PurgeStats {
  finishedAt: string
  counts: Record<string, number>
}

export function usePurgeStats() {
  return useQuery({
    queryKey: queryKeys.purgeStats,
    queryFn: async () => {
      const list = await unwrap<components['schemas']['SystemJobList']>(
        api.GET('/system/jobs', {
          params: { query: { kind: 'PURGE', status: 'SUCCEEDED', limit: 1 } },
        }),
      )
      const job = list.items[0]
      if (!job?.result) return null
      const finishedAt = job.result.finishedAt
      const counts = job.result.counts as Record<string, number> | undefined
      if (typeof finishedAt !== 'string' || !counts) return null
      return { finishedAt, counts } satisfies PurgeStats
    },
    staleTime: 60_000,
  })
}

/** Human labels for the purge result counts (CFG§2 last-run stats). */
export const PURGE_COUNT_LABELS: Record<string, string> = {
  pages: 'pages',
  revisions: 'revisions',
  sessions: 'sessions',
  jobs: 'jobs',
  page_views: 'page views',
  deleted_records: 'deleted records',
}
