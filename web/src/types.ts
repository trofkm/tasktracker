export type Status = 'backlog' | 'todo' | 'in-progress' | 'done' | 'postponed'

export interface Attachment {
  name: string
  size: number
  mime: string
  isImage: boolean
  modTime: string
}

export interface Progress {
  done: number
  total: number
}

export interface Task {
  id: string
  status: Status
  title: string
  type: string
  priority: string
  labels: string[]
  created: string
  updated: string
  order: number
  hasOrder: boolean
  parent?: string
  blockedBy: string[]
  blocks: string[]
  children: string[]
  blocked: boolean
  progress?: Progress
  body?: string
  attachments: Attachment[]
  version: string
  warnings?: string[]
}

export interface Board {
  columns: Record<Status, Task[]>
  warnings?: string[]
  root: string
}

export type RelationField = 'parent' | 'blockedBy'

export interface DeleteReference {
  id: string
  title: string
  status: Status
  field: RelationField
}

export interface DeleteImpact {
  references: DeleteReference[]
}
