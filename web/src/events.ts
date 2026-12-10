import type { QueryClient } from '@tanstack/react-query'
import { isTask } from './api'
import { applyDelete, applyUpsert, boardQueryKey } from './boardCache'
import type { Board, Task } from './types'

const eventTaskUpserted = 'task.upserted'
const eventTaskDeleted = 'task.deleted'
const eventBoardReload = 'board.reload'

// attachEventStream listens to server events and keeps the board cache warm.
// The returned function closes the stream and must run on unmount.
export function attachEventStream(queryClient: QueryClient): () => void {
  const source = new EventSource('/api/events')

  const refetchBoard = () => {
    void queryClient.invalidateQueries({ queryKey: boardQueryKey })
  }

  const onUpserted = (event: MessageEvent) => {
    const board = queryClient.getQueryData<Board>(boardQueryKey)
    const task = parseTask(event.data)
    if (!board || !task) {
      return
    }
    queryClient.setQueryData<Board>(boardQueryKey, applyUpsert(board, task))
  }

  const onDeleted = (event: MessageEvent) => {
    const board = queryClient.getQueryData<Board>(boardQueryKey)
    const id = parseID(event.data)
    if (!board || !id) {
      return
    }
    queryClient.setQueryData<Board>(boardQueryKey, applyDelete(board, id))
  }

  // Reconnecting always refetches: missed events are never replayed.
  source.addEventListener('open', refetchBoard)
  source.addEventListener(eventTaskUpserted, onUpserted)
  source.addEventListener(eventTaskDeleted, onDeleted)
  source.addEventListener(eventBoardReload, refetchBoard)

  return () => {
    source.close()
  }
}

function parseJSON(data: unknown): unknown {
  if (typeof data !== 'string') {
    return null
  }
  try {
    return JSON.parse(data) as unknown
  } catch {
    return null
  }
}

function parseTask(data: unknown): Task | null {
  const value = parseJSON(data)
  return isTask(value) ? value : null
}

function parseID(data: unknown): string | null {
  const value = parseJSON(data)
  if (typeof value === 'object' && value !== null && 'id' in value) {
    const id = (value as { id: unknown }).id
    if (typeof id === 'string') {
      return id
    }
  }
  return null
}
