import type { Board, DeleteImpact, Status, Task } from './types'

export class ApiError extends Error {
  readonly status: number
  readonly code?: string
  readonly task?: Task

  constructor(message: string, status: number, code?: string, task?: Task) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.task = task
  }
}

interface ErrorBody {
  error: string
  code?: string
}

export function isTask(value: unknown): value is Task {
  return (
    typeof value === 'object' &&
    value !== null &&
    'id' in value &&
    'version' in value &&
    typeof (value as { id: unknown }).id === 'string'
  )
}

function isErrorBody(value: unknown): value is ErrorBody {
  return (
    typeof value === 'object' &&
    value !== null &&
    'error' in value &&
    typeof (value as { error: unknown }).error === 'string'
  )
}

async function toApiError(response: Response): Promise<ApiError> {
  let body: unknown
  try {
    body = await response.json()
  } catch {
    body = undefined
  }
  if (response.status === 409 && isTask(body)) {
    return new ApiError('the task changed on disk', response.status, 'conflict', body)
  }
  if (isErrorBody(body)) {
    return new ApiError(body.error, response.status, body.code)
  }
  return new ApiError(response.statusText || 'request failed', response.status)
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, init)
  if (!response.ok) {
    throw await toApiError(response)
  }
  if (response.status === 204) {
    return undefined as T
  }
  return (await response.json()) as T
}

function jsonHeaders(): Record<string, string> {
  return {
    Accept: 'application/json',
    'Content-Type': 'application/json',
  }
}

export function fetchBoard(): Promise<Board> {
  return request<Board>('/api/board')
}

export function fetchTask(id: string): Promise<Task> {
  return request<Task>(`/api/tasks/${encodeURIComponent(id)}`)
}

export interface CreateTaskInput {
  title: string
  type: string
  priority: string
  labels: string[]
  body: string
  status: Status
  parent?: string
  blockedBy?: string[]
  /** Upload token whose staged files move into the new task folder. */
  stage?: string
}

export function createTask(input: CreateTaskInput): Promise<Task> {
  return request<Task>('/api/tasks', {
    method: 'POST',
    headers: jsonHeaders(),
    body: JSON.stringify(input),
  })
}

export interface UpdateTaskInput {
  title: string
  type: string
  priority: string
  labels: string[]
  body: string
  parent: string
  blockedBy: string[]
}

export function updateTask(id: string, version: string, input: UpdateTaskInput): Promise<Task> {
  return request<Task>(`/api/tasks/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    headers: { ...jsonHeaders(), 'If-Match': version },
    body: JSON.stringify(input),
  })
}

export interface MoveTaskInput {
  status: Status
  beforeId?: string
  afterId?: string
}

export function moveTask(id: string, input: MoveTaskInput): Promise<Task> {
  return request<Task>(`/api/tasks/${encodeURIComponent(id)}/move`, {
    method: 'POST',
    headers: jsonHeaders(),
    body: JSON.stringify(input),
  })
}

export function attachmentURL(taskID: string, name: string): string {
  return `/api/tasks/${encodeURIComponent(taskID)}/files/${encodeURIComponent(name)}`
}

export function stagedAttachmentURL(token: string, name: string): string {
  return `/api/uploads/${encodeURIComponent(token)}/${encodeURIComponent(name)}`
}

export async function uploadAttachments(taskID: string, files: File[]): Promise<string[]> {
  return uploadFiles(`/api/tasks/${encodeURIComponent(taskID)}/attachments`, files)
}

export async function stageAttachments(token: string, files: File[]): Promise<string[]> {
  return uploadFiles(`/api/uploads/${encodeURIComponent(token)}`, files)
}

async function uploadFiles(url: string, files: File[]): Promise<string[]> {
  const form = new FormData()
  for (const file of files) {
    form.append('file', file, file.name)
  }
  const response = await fetch(url, {
    method: 'POST',
    headers: { Accept: 'application/json' },
    body: form,
  })
  if (!response.ok) {
    throw await toApiError(response)
  }
  const body = (await response.json()) as { names?: string[] }
  return body.names ?? []
}

export async function deleteAttachment(taskID: string, name: string): Promise<void> {
  await request<void>(`/api/tasks/${encodeURIComponent(taskID)}/files/${encodeURIComponent(name)}`, {
    method: 'DELETE',
    headers: { Accept: 'application/json' },
  })
}

export function deleteStagedAttachment(token: string, name: string): Promise<void> {
  return request<void>(stagedAttachmentURL(token, name), {
    method: 'DELETE',
    headers: { Accept: 'application/json' },
  })
}

export function fetchDeleteImpact(id: string): Promise<DeleteImpact> {
  return request<DeleteImpact>(`/api/tasks/${encodeURIComponent(id)}/delete-impact`)
}

export async function deleteTask(id: string): Promise<void> {
  await request<void>(`/api/tasks/${encodeURIComponent(id)}`, {
    method: 'DELETE',
    headers: { Accept: 'application/json' },
  })
}
