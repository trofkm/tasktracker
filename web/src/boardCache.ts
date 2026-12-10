import { TASK_STATUSES } from './taskFields'
import type { Board, Status, Task } from './types'

export const boardQueryKey = ['board'] as const

function isStatus(value: string): value is Status {
  return (TASK_STATUSES as readonly string[]).includes(value)
}

export function applyUpsert(board: Board, task: Task): Board {
  if (!isStatus(task.status)) {
    return board
  }

  const columns = { ...board.columns }
  for (const status of TASK_STATUSES) {
    const column = board.columns[status] ?? []
    columns[status] = status === task.status ? insertTask(column, task) : removeTask(column, task.id)
  }
  return { ...board, columns }
}

export function applyDelete(board: Board, id: string): Board {
  const columns = { ...board.columns }
  for (const status of TASK_STATUSES) {
    columns[status] = removeTask(board.columns[status] ?? [], id)
  }
  return { ...board, columns }
}

function insertTask(column: Task[], task: Task): Task[] {
  return [...removeTask(column, task.id), task].sort(compareTasks)
}

function removeTask(column: Task[], id: string): Task[] {
  return column.filter((task) => task.id !== id)
}

// Mirrors the server's ordering: tasks without an explicit order go last.
function compareTasks(a: Task, b: Task): number {
  if (a.hasOrder !== b.hasOrder) {
    return a.hasOrder ? -1 : 1
  }
  if (a.hasOrder && a.order !== b.order) {
    return a.order - b.order
  }
  if (a.created !== b.created) {
    return a.created < b.created ? -1 : 1
  }
  return a.id < b.id ? -1 : a.id > b.id ? 1 : 0
}
