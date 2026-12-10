import type { Task } from './types'

export interface BoardFilter {
  text: string
  type: string
  priority: string
  label: string
  ready: boolean
  parent: string
}

export const emptyFilter: BoardFilter = {
  text: '',
  type: '',
  priority: '',
  label: '',
  ready: false,
  parent: '',
}

export function isFilterActive(filter: BoardFilter): boolean {
  return (
    filter.text.trim() !== '' ||
    filter.type !== '' ||
    filter.priority !== '' ||
    filter.label !== '' ||
    filter.ready ||
    filter.parent !== ''
  )
}

export function filterTasks(tasks: readonly Task[], filter: BoardFilter): Task[] {
  const text = filter.text.trim().toLowerCase()
  return tasks.filter((task) => {
    if (text !== '' && !task.id.toLowerCase().includes(text) && !task.title.toLowerCase().includes(text)) {
      return false
    }
    if (filter.type !== '' && task.type !== filter.type) {
      return false
    }
    if (filter.priority !== '' && task.priority !== filter.priority) {
      return false
    }
    if (filter.label !== '' && !task.labels.includes(filter.label)) {
      return false
    }
    if (filter.ready && task.blocked) {
      return false
    }
    if (filter.parent !== '' && task.parent !== filter.parent) {
      return false
    }
    return true
  })
}

export function labelsOf(tasks: readonly Task[]): string[] {
  const labels = new Set<string>()
  for (const task of tasks) {
    for (const label of task.labels) {
      labels.add(label)
    }
  }
  return [...labels].sort((a, b) => a.localeCompare(b))
}

const params = {
  text: 'q',
  type: 'type',
  priority: 'priority',
  label: 'label',
  ready: 'ready',
  parent: 'parent',
} as const

// filterKeys lets URL sync drop this module's stale parameters without touching the rest.
export const filterKeys: readonly string[] = Object.values(params)

export function parseFilter(search: string): BoardFilter {
  const query = new URLSearchParams(search)
  return {
    text: query.get(params.text) ?? '',
    type: query.get(params.type) ?? '',
    priority: query.get(params.priority) ?? '',
    label: query.get(params.label) ?? '',
    ready: query.get(params.ready) === '1',
    parent: query.get(params.parent) ?? '',
  }
}

export function filterParams(filter: BoardFilter): URLSearchParams {
  const query = new URLSearchParams()
  if (filter.text.trim() !== '') {
    query.set(params.text, filter.text)
  }
  if (filter.type !== '') {
    query.set(params.type, filter.type)
  }
  if (filter.priority !== '') {
    query.set(params.priority, filter.priority)
  }
  if (filter.label !== '') {
    query.set(params.label, filter.label)
  }
  if (filter.ready) {
    query.set(params.ready, '1')
  }
  if (filter.parent !== '') {
    query.set(params.parent, filter.parent)
  }
  return query
}
