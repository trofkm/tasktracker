import { TASK_STATUSES } from '../taskFields'
import type { Board, Status, Task } from '../types'

type TaskSeed = Partial<Task> & Pick<Task, 'id' | 'status'>

export function makeTask(seed: TaskSeed): Task {
  return {
    id: seed.id,
    status: seed.status,
    title: seed.title ?? seed.id,
    type: seed.type ?? 'task',
    priority: seed.priority ?? 'medium',
    labels: seed.labels ?? [],
    created: seed.created ?? '2026-01-01T00:00:00Z',
    updated: seed.updated ?? '2026-01-01T00:00:00Z',
    order: seed.order ?? 0,
    hasOrder: seed.hasOrder ?? true,
    parent: seed.parent,
    blockedBy: seed.blockedBy ?? [],
    blocks: seed.blocks ?? [],
    children: seed.children ?? [],
    blocked: seed.blocked ?? false,
    progress: seed.progress,
    body: seed.body,
    attachments: seed.attachments ?? [],
    version: seed.version ?? 'v1',
    warnings: seed.warnings,
  }
}

export function makeColumns(lists: Partial<Record<Status, Task[]>>): Record<Status, Task[]> {
  const columns = {} as Record<Status, Task[]>
  for (const status of TASK_STATUSES) {
    columns[status] = lists[status] ?? []
  }
  return columns
}

export function makeBoard(lists: Partial<Record<Status, Task[]>>, root = '.tasktracker'): Board {
  return { columns: makeColumns(lists), root }
}
