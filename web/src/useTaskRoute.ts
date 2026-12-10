import { useCallback, useEffect, useState } from 'react'

const taskPrefix = '/task/'

function readTaskID(): string | null {
  if (!window.location.pathname.startsWith(taskPrefix)) {
    return null
  }
  try {
    const id = decodeURIComponent(window.location.pathname.slice(taskPrefix.length))
    return id === '' ? null : id
  } catch {
    return null
  }
}

export function useTaskRoute() {
  const [taskID, setTaskID] = useState<string | null>(readTaskID)

  useEffect(() => {
    const onPopState = () => setTaskID(readTaskID())
    window.addEventListener('popstate', onPopState)
    return () => window.removeEventListener('popstate', onPopState)
  }, [])

  const openTask = useCallback((id: string) => {
    const search = window.location.search
    const path = `${taskPrefix}${encodeURIComponent(id)}${search}`
    if (`${window.location.pathname}${search}` !== path) {
      window.history.pushState({}, '', path)
    }
    setTaskID(id)
  }, [])

  const closeTask = useCallback(() => {
    const search = window.location.search
    const path = `/${search}`
    if (`${window.location.pathname}${search}` !== path) {
      window.history.pushState({}, '', path)
    }
    setTaskID(null)
  }, [])

  return { taskID, openTask, closeTask }
}
