import { useMutation, useQuery } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

/**
 * The export API (specs/api.md §2.10): the formats list, the enqueue and
 * the download. Job polling is the shared useJob from the collections api.
 */

export type ExportScope = 'PAGE' | 'PAGE_TREE' | 'SPACE' | 'WORKSPACE'
export type ExportFormat = components['schemas']['ExportRequest']['format']

/** useExportFormats lists the formats the instance offers, in recommendation order. */
export function useExportFormats() {
  return useQuery({
    queryKey: queryKeys.exportFormats,
    queryFn: () =>
      unwrap(api.GET('/exports/formats')) as Promise<components['schemas']['ExportFormats']>,
    staleTime: 5 * 60 * 1000,
  })
}

export interface CreateExportInput {
  scope: ExportScope
  pageId?: string
  spaceId?: string
  format: ExportFormat
}

/** useCreateExport enqueues an EXPORT job and resolves to its job id. */
export function useCreateExport() {
  return useMutation({
    mutationFn: (input: CreateExportInput) =>
      unwrap(api.POST('/exports', { body: input as never })).then(
        (accepted) => (accepted as components['schemas']['JobAccepted']).jobId,
      ),
  })
}

/**
 * downloadExportZip saves the finished archive. The name comes from the
 * Content-Disposition header; parseAs keeps the ZIP out of text parsing.
 */
export async function downloadExportZip(jobId: string): Promise<void> {
  const result = await api.GET('/exports/{jobId}/download', {
    params: { path: { jobId } },
    parseAs: 'blob',
  })
  if (!result.response.ok) {
    throw new Error(`export download failed: ${result.response.status}`)
  }
  const blob = result.data as Blob // present: the response is ok.
  const disposition = result.response.headers.get('Content-Disposition') ?? ''
  const named = /filename="([^"]+)"/.exec(disposition)
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = named?.[1] ?? 'export.zip'
  link.click()
  URL.revokeObjectURL(url)
}
