import type { Status } from './types'

export const TASK_TYPES = ['task', 'bug', 'feature'] as const

export const TASK_PRIORITIES = ['low', 'medium', 'high', 'critical'] as const

export const TASK_STATUSES: readonly Status[] = ['backlog', 'todo', 'in-progress', 'done', 'postponed']
