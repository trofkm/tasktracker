import { closestCorners, type CollisionDetection } from '@dnd-kit/core'
import type { Status, Task } from './types'
import { statusFromDroppableID, statusOfDroppableID, taskSortableID } from './dndIds'

// boardCollision ranks only the droppables of the column under the pointer.
// Left to closestCorners alone, a card hanging left of the pointer loses its
// own column to nothing: the source column is always closer by corners, so a
// sideways drag never leaves it. Columns keep their content height, so the
// pointer's x picks the column; y only has to be below the column headers.
export const boardCollision: CollisionDetection = (args) => {
  const column = columnUnderPointer(args)
  if (column === null) {
    return closestCorners(args)
  }
  const containers = args.droppableContainers.filter(
    (container) => statusOfDroppableID(String(container.id)) === column,
  )
  return closestCorners({ ...args, droppableContainers: containers })
}

function columnUnderPointer(args: Parameters<CollisionDetection>[0]): Status | null {
  const { pointerCoordinates, droppableContainers, droppableRects } = args
  if (!pointerCoordinates) {
    return null
  }

  let nearest: { status: Status; distance: number } | null = null
  let top = Number.POSITIVE_INFINITY
  for (const container of droppableContainers) {
    const status = statusFromDroppableID(String(container.id))
    const rect = droppableRects.get(container.id)
    if (status === null || !rect) {
      continue
    }
    top = Math.min(top, rect.top)
    const distance =
      pointerCoordinates.x < rect.left
        ? rect.left - pointerCoordinates.x
        : pointerCoordinates.x > rect.right
          ? pointerCoordinates.x - rect.right
          : 0
    if (nearest === null || distance < nearest.distance) {
      nearest = { status, distance }
    }
  }

  if (nearest === null || pointerCoordinates.y < top) {
    return null
  }
  return nearest.status
}

export interface DropResult {
  id: string
  status: Status
  beforeId?: string
  afterId?: string
}

export function resolveDrop(columns: Record<Status, Task[]>, activeID: string, overID: string): DropResult | null {
  if (activeID === overID) {
    return null
  }

  const tasks = new Map<string, Task>()
  for (const status of Object.keys(columns) as Status[]) {
    for (const task of columns[status]) {
      tasks.set(taskSortableID(task), task)
    }
  }

  const active = tasks.get(activeID)
  if (!active) {
    return null
  }

  const columnStatus = statusFromDroppableID(overID)
  if (columnStatus) {
    const columnTasks = columns[columnStatus]
    if (!columnTasks) {
      return null
    }
    const destination = columnTasks.filter((task) => !sameTask(task, active))
    return dropResult(active, columnStatus, destination, destination.length)
  }

  const over = tasks.get(overID)
  if (!over) {
    return null
  }

  const full = columns[over.status]
  const activeIndex = full.findIndex((task) => sameTask(task, active))
  const overIndex = full.findIndex((task) => sameTask(task, over))
  const destination = full.filter((task) => !sameTask(task, active))
  let overDestIndex = destination.findIndex((task) => sameTask(task, over))
  if (overDestIndex < 0) {
    overDestIndex = destination.length
  }
  const draggingDown = active.status === over.status && activeIndex !== -1 && activeIndex < overIndex
  let insertIndex = draggingDown ? overDestIndex + 1 : overDestIndex
  if (insertIndex > destination.length) {
    insertIndex = destination.length
  }
  return dropResult(active, over.status, destination, insertIndex)
}

function dropResult(active: Task, status: Status, destination: Task[], index: number): DropResult {
  return {
    id: active.id,
    status,
    beforeId: destination[index - 1]?.id,
    afterId: destination[index]?.id,
  }
}

function sameTask(a: Task, b: Task): boolean {
  return a.id === b.id && a.status === b.status
}
