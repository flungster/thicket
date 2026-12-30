import { useEffect } from 'react'

/**
 * usePageTitle sets the tab title to `<title> · Thicket` while mounted, and
 * back to `Thicket` when the component unmounts (FE§8.5). An empty title
 * keeps the app title.
 */
export function usePageTitle(title: string | null | undefined) {
  useEffect(() => {
    document.title = title ? `${title} · Thicket` : 'Thicket'
    return () => {
      document.title = 'Thicket'
    }
  }, [title])
}
