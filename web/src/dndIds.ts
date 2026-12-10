import type { Status, Task } from './types'

const columnPrefix = 'column:'
const sortableSeparator = ':'

export function taskSortableID(task: Task): string {
  return `${task.status}${sortableSeparator}${task.id}`
}

// taskIDFromSortableID splits status and id at the first separator.
export function taskIDFromSortableID(id: string): string | null {
  const index = id.indexOf(sortableSeparator)
  return index < 0 ? null : id.slice(index + sortableSeparator.length)
}

export function columnDroppableID(status: Status): string {
  return `${columnPrefix}${status}`
}

export function statusFromDroppableID(id: string): Status | null {
  if (!id.startsWith(columnPrefix)) {
    return null
  }
  return id.slice(columnPrefix.length) as Status
}

// statusOfDroppableID is the column of a droppable: the column itself or a card
// inside it.
export function statusOfDroppableID(id: string): Status | null {
  const column = statusFromDroppableID(id)
  if (column) {
    return column
  }
  const index = id.indexOf(sortableSeparator)
  return index < 0 ? null : (id.slice(0, index) as Status)
}
