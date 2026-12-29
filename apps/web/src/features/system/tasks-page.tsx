import { useState } from 'react'
import { cn } from '../../lib/cn'
import { useSystemJobs } from './api'
import { SystemLayout } from './system-layout'

const STATUS_FILTERS = ['', 'QUEUED', 'RUNNING', 'SUCCEEDED', 'FAILED'] as const

function formatDate(iso: string): string {
  return new Date(iso).toLocaleString()
}

/**
 * TasksPage (/system/tasks, FE§2): the read-only job listing, newest
 * first, with a status filter and cursor pagination (API§2.11). There is
 * no run or retry here by design.
 */
export function TasksPage() {
  const [status, setStatus] = useState('')
  const [cursor, setCursor] = useState<string | undefined>(undefined)
  const { data, isPending } = useSystemJobs({ status: status || undefined, cursor })

  function changeStatus(next: string) {
    setStatus(next)
    setCursor(undefined)
  }

  return (
    <SystemLayout>
      <div data-testid="system-tasks-page">
        <div className="flex items-center gap-3">
          <label className="flex items-center gap-2 text-sm text-text">
            Status
            <select
              value={status}
              onChange={(e) => changeStatus(e.target.value)}
              className="rounded-control border border-border bg-bg px-2 py-1 text-sm text-text"
            >
              {STATUS_FILTERS.map((value) => (
                <option key={value} value={value}>
                  {value === '' ? 'All' : value}
                </option>
              ))}
            </select>
          </label>
          <button
            type="button"
            className="text-sm text-accent underline"
            onClick={() => changeStatus('')}
          >
            Refresh
          </button>
        </div>

        {isPending ? (
          <p className="mt-4 text-sm text-text-muted">Loading jobs…</p>
        ) : data && data.items.length > 0 ? (
          <table className="mt-4 w-full text-left text-sm" data-testid="jobs-table">
            <thead>
              <tr className="border-b border-border text-text-muted">
                <th className="py-1 pr-4 font-medium">Kind</th>
                <th className="py-1 pr-4 font-medium">Status</th>
                <th className="py-1 pr-4 font-medium">Created</th>
                <th className="py-1 pr-4 font-medium">Finished</th>
                <th className="py-1 font-medium">Error</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((job) => (
                <tr key={job.id} className="border-b border-border align-top">
                  <td className="py-1 pr-4 text-text">{job.kind}</td>
                  <td
                    className={cn(
                      'py-1 pr-4',
                      job.status === 'FAILED' ? 'text-danger' : 'text-text',
                    )}
                  >
                    {job.status}
                  </td>
                  <td className="py-1 pr-4 text-text-muted">{formatDate(job.createdAt)}</td>
                  <td className="py-1 pr-4 text-text-muted">
                    {job.finishedAt ? formatDate(job.finishedAt) : '—'}
                  </td>
                  <td className="py-1 font-mono text-xs text-text-muted">{job.error ?? ''}</td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : (
          <p className="mt-4 text-sm text-text-muted">No jobs.</p>
        )}

        {data?.nextCursor ? (
          <button
            type="button"
            className="mt-3 text-sm text-accent underline"
            data-testid="load-more"
            onClick={() => setCursor(data.nextCursor ?? undefined)}
          >
            Load more
          </button>
        ) : null}
      </div>
    </SystemLayout>
  )
}
