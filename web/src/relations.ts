import type { Board, Status, Task } from './types'

export function allTasks(board: Board): Task[] {
  return [
    ...board.columns.todo,
    ...board.columns['in-progress'],
    ...board.columns.done,
    ...board.columns.postponed,
  ]
}

export function findTask(tasks: readonly Task[], id: string): Task | undefined {
  return tasks.find((task) => task.id === id)
}

export function matchesTask(task: Task, query: string): boolean {
  const text = query.trim().toLowerCase()
  if (text === '') {
    return false
  }
  return task.id.toLowerCase().includes(text) || task.title.toLowerCase().includes(text)
}

// descendantIDs returns tasks below id in the parent chain.
export function descendantIDs(tasks: readonly Task[], id: string): Set<string> {
  return closure(tasks, id, (task) => task.children)
}

// dependentIDs returns tasks that depend on id through blockedBy, directly or
// transitively. Making any of them a blocker of id would create a cycle.
export function dependentIDs(tasks: readonly Task[], id: string): Set<string> {
  return closure(tasks, id, (task) => task.blocks)
}

function closure(tasks: readonly Task[], start: string, edges: (task: Task) => string[]): Set<string> {
  const seen = new Set<string>()
  const pending = [start]
  while (pending.length > 0) {
    const id = pending.pop()
    if (id === undefined) {
      continue
    }
    const task = findTask(tasks, id)
    if (!task) {
      continue
    }
    for (const next of edges(task)) {
      if (seen.has(next)) {
        continue
      }
      seen.add(next)
      pending.push(next)
    }
  }
  seen.delete(start)
  return seen
}

// moveWarnings lists what the human should confirm before dropping a task into
// status. Moves are never blocked, only announced.
export function moveWarnings(task: Task, status: Status, tasks: readonly Task[]): string[] {
  if (task.status === status) {
    return []
  }
  if (status !== 'in-progress' && status !== 'done') {
    return []
  }
  const warnings: string[] = []

  const openBlockers = task.blockedBy.filter((id) => findTask(tasks, id)?.status !== 'done')
  if (task.blocked && openBlockers.length > 0) {
    const list = openBlockers
      .map((id) => {
        const blocker = findTask(tasks, id)
        return blocker ? `${blocker.id} (${blocker.status})` : `${id} (missing)`
      })
      .join(', ')
    warnings.push(`This task is blocked by ${list}.`)
  }

  if (status === 'done' && task.progress && task.progress.done < task.progress.total) {
    const openChildren = task.children.filter((id) => findTask(tasks, id)?.status !== 'done')
    warnings.push(
      openChildren.length > 0
        ? `${task.id} has open subtasks: ${openChildren.join(', ')}.`
        : `${task.id} has unfinished subtasks.`,
    )
  }

  return warnings
}
