import { createContext } from 'react'

/**
 * RowTracking tells the grid around a cell that this client changed a row
 * (COL§3.3). Outside a grid nothing listens.
 */
export const RowTracking = createContext<(rowId: string) => void>(() => {})
