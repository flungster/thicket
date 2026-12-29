import { useMutation, useQuery } from '@tanstack/react-query'
import type { components, paths } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

/**
 * The export API (specs/api.md §2.10): the formats list, the enqueue and
 * the download. Job polling is the shared useJob from the collections api.
 */

// The unions come from the generated OpenAPI types, not hand-written copies (R7-F27).
export type ExportScope = components['schemas']['ExportRequest']['scope']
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

// The request body is the generated ExportRequest (R7-F27): no hand-written copy.
export type CreateExportInput = components['schemas']['ExportRequest']

/** useCreateExport enqueues an EXPORT job and resolves to its job id. */
export function useCreateExport() {
  return useMutation({
    mutationFn: (input: CreateExportInput) =>
      unwrap(api.POST('/exports', { body: input })).then(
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

/** The archive kinds POST /imports accepts (API§2.10), from the multipart schema. */
export type ImportSource =
  paths['/imports']['post']['requestBody']['content']['multipart/form-data']['source']

export interface CreateImportInput {
  file: File
  source: ImportSource
  spaceId?: string
  parentId?: string
}

/**
 * useCreateImport uploads the archive and enqueues the IMPORT job
 * (API§2.10); it resolves to the job id to poll with useJob.
 */
export function useCreateImport() {
  return useMutation({
    mutationFn: (input: CreateImportInput) => {
      const form = new FormData()
      form.append('file', input.file)
      form.append('source', input.source)
      if (input.spaceId) form.append('spaceId', input.spaceId)
      if (input.parentId) form.append('parentId', input.parentId)
      return unwrap(
        api.POST('/imports', {
          // FormData holds the multipart fields; openapi-fetch sends it untouched.
          body: form as never,
        }),
      ).then((accepted) => (accepted as components['schemas']['JobAccepted']).jobId)
    },
  })
}

/** The IMPORT job's result (MD§7.1): what the archive contained and what went wrong. */
export interface ImportReport {
  pages: number
  attachments?: number
  spaces?: string[]
  issues?: { file: string; reason: string }[]
  linksResolved?: number // page links rewritten to pages of this import (API§2.10)
  linksUnresolved?: number // page links left as they are (outside, unknown)
}
