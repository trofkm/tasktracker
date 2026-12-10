import type { Status, Task } from './types'
import { statusFromDroppableID, taskSortableID } from './dndIds'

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
