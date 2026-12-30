import { FileText, Table } from 'lucide-react'
import { cn } from '../lib/cn'

/**
 * PageIcon renders a page's emoji icon, or a default lucide icon when the
 * page has none (V1.1-T01a): a table for collections, a plain page for
 * everything else. Icons are decorative (FE§8.1); the title carries the name.
 */
export function PageIcon({
  icon,
  isCollection,
  className,
}: {
  icon?: string | null
  isCollection?: boolean
  className?: string
}) {
  if (icon) {
    return (
      <span aria-hidden className={cn('shrink-0', className)}>
        {icon}
      </span>
    )
  }
  const Fallback = isCollection ? Table : FileText
  return <Fallback aria-hidden className={cn('h-4 w-4 shrink-0 text-text-muted', className)} />
}
