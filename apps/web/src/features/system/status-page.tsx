import { cn } from '../../lib/cn'
import { useSystemStatus } from './api'
import { SystemLayout } from './system-layout'

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes
  let unit = 'B'
  for (const next of units) {
    if (value < 1024) break
    value /= 1024
    unit = next
  }
  return `${value.toFixed(1)} ${unit}`
}

function formatUptime(seconds: number): string {
  if (seconds < 60) return `${seconds}s`
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m`
  const hours = Math.floor(seconds / 3600)
  if (hours < 48) return `${hours}h`
  return `${Math.floor(hours / 24)}d`
}

/**
 * StatusPage (/system/status, FE§2): the running version, database facts
 * and the health checks, read only (API§2.11).
 */
export function StatusPage() {
  const { data, isError } = useSystemStatus()
  return (
    <SystemLayout>
      <div data-testid="system-status-page">
        {isError ? <p className="text-sm text-text-muted">The status is unavailable.</p> : null}
        {data ? (
          <>
            <dl className="grid grid-cols-2 gap-x-6 gap-y-2 text-sm">
              <dt className="text-text-muted">Version</dt>
              <dd className="text-text">{data.version}</dd>
              <dt className="text-text-muted">Commit</dt>
              <dd className="font-mono text-text">{data.commit}</dd>
              <dt className="text-text-muted">Schema version</dt>
              <dd className="text-text">{data.schemaVersion}</dd>
              <dt className="text-text-muted">Postgres</dt>
              <dd className="text-text">{data.postgresVersion}</dd>
              <dt className="text-text-muted">Database size</dt>
              <dd className="text-text">{formatBytes(data.dbSizeBytes)}</dd>
              <dt className="text-text-muted">Free on /data</dt>
              <dd className="text-text">{formatBytes(data.dataDirFreeBytes)}</dd>
              <dt className="text-text-muted">Uptime</dt>
              <dd className="text-text">{formatUptime(data.uptimeSeconds)}</dd>
            </dl>

            <h2 className="mt-6 text-sm font-medium text-text">Health</h2>
            <ul className="mt-2 flex flex-col gap-1" data-testid="health-list">
              {data.health.map((item) => (
                <li key={item.name} className="flex items-baseline gap-2 text-sm">
                  <span
                    className={cn(
                      'inline-block size-2 shrink-0 rounded-full',
                      item.ok ? 'bg-accent' : 'bg-danger',
                    )}
                    aria-hidden
                  />
                  <span className="text-text">{item.name}</span>
                  <span className="text-text-muted">{item.ok ? 'ok' : 'failed'}</span>
                  {item.message ? <span className="text-text-muted">— {item.message}</span> : null}
                </li>
              ))}
            </ul>
          </>
        ) : null}
      </div>
    </SystemLayout>
  )
}
