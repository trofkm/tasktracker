import { useCallback, useEffect, useState } from 'react'
import { emptyFilter, filterKeys, filterParams, parseFilter, type BoardFilter } from './filters'

function syncSearch(filter: BoardFilter) {
  const query = new URLSearchParams(window.location.search)
  for (const key of filterKeys) {
    query.delete(key)
  }
  for (const [key, value] of filterParams(filter)) {
    query.set(key, value)
  }
  const search = query.toString()
  window.history.replaceState({}, '', `${window.location.pathname}${search === '' ? '' : `?${search}`}`)
}

// useBoardFilters keeps the board filter in the URL so a filtered board can be
// shared and survives reload. Edits replace the history entry.
export function useBoardFilters() {
  const [filter, setFilter] = useState<BoardFilter>(() => parseFilter(window.location.search))

  useEffect(() => {
    syncSearch(filter)
  }, [filter])

  useEffect(() => {
    const onPopState = () => setFilter(parseFilter(window.location.search))
    window.addEventListener('popstate', onPopState)
    return () => window.removeEventListener('popstate', onPopState)
  }, [])

  const update = useCallback((patch: Partial<BoardFilter>) => {
    setFilter((current) => ({ ...current, ...patch }))
  }, [])

  const clear = useCallback(() => update(emptyFilter), [update])

  return { filter, update, clear }
}
