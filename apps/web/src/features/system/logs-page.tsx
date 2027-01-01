import { useState } from 'react'
import { cn } from '../../lib/cn'
import { Skeleton } from '../../components/ui/skeleton'
import { useSystemLogs } from './api'
import { SystemLayout } from './system-layout'

const LEVELS = ['', 'DEBUG', 'INFO', 'WARN', 'ERROR'] as const

function formatTime(iso: string): string {
  return new Date(iso).toISOString().slice(11, 23)
}

/**
 * LogsPage (/system/logs, FE§2): the buffered log lines, oldest first,
 * with a level filter (API§2.11). Read only; the ring holds the last 1,000
 * lines of this process.
 */
export function LogsPage() {
  const [level, setLevel] = useState('')
  const { data, isPending } = useSystemLogs(level)

  return (
    <SystemLayout>
      <div data-testid="system-logs-page">
        <label className="flex items-center gap-2 text-sm text-text">
          Level
          <select
            value={level}
            onChange={(e) => setLevel(e.target.value)}
            className="rounded-control border border-border bg-bg px-2 py-1 text-sm text-text"
          >
            {LEVELS.map((value) => (
              <option key={value} value={value}>
                {value === '' ? 'All' : `At least ${value}`}
              </option>
            ))}
          </select>
        </label>

        {isPending ? (
          <Skeleton className="mt-4" />
        ) : data && data.items.length > 0 ? (
          <ul
            className="mt-4 max-h-[60vh] overflow-y-auto rounded border border-border bg-bg-subtle p-3 font-mono text-xs"
            data-testid="log-lines"
          >
            {data.items.map((line, index) => (
              <li key={`${line.time}-${index}`} className="flex gap-2 whitespace-pre-wrap">
                <span className="shrink-0 text-text-muted">{formatTime(line.time)}</span>
                <span
                  className={cn('shrink-0', line.level === 'ERROR' ? 'text-danger' : 'text-text')}
                >
                  {line.level}
                </span>
                <span className="text-text">{line.message}</span>
              </li>
            ))}
          </ul>
        ) : (
          <p className="mt-4 text-sm text-text-muted">No log lines.</p>
        )}
      </div>
    </SystemLayout>
  )
}
