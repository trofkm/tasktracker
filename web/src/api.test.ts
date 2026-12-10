import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  ApiError,
  deleteAttachment,
  deleteTask,
  fetchDeleteImpact,
  updateTask,
  uploadAttachments,
  type UpdateTaskInput,
} from './api'
import { makeTask } from './test/fixtures'

const input: UpdateTaskInput = {
  title: 'Mine',
  type: 'task',
  priority: 'medium',
  labels: [],
  body: '',
  parent: '',
  blockedBy: [],
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('updateTask', () => {
  it('sends If-Match and resolves a 409 with the current task', async () => {
    const current = makeTask({ id: 'TASK-0001', status: 'todo', version: 'v2' })
    const fetchMock = vi.fn<typeof fetch>(async () => jsonResponse(current, 409))
    vi.stubGlobal('fetch', fetchMock)

    await expect(updateTask('TASK-0001', 'v1', input)).rejects.toMatchObject({
      status: 409,
      task: { version: 'v2' },
    })

    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toBe('/api/tasks/TASK-0001')
    expect((init?.headers as Record<string, string>)['If-Match']).toBe('v1')
  })

  it('parses error envelopes', async () => {
    vi.stubGlobal('fetch', vi.fn<typeof fetch>(async () => jsonResponse({ error: 'boom', code: 'conflict' }, 409)))

    await expect(updateTask('TASK-0001', 'v1', input)).rejects.toMatchObject({
      status: 409,
      code: 'conflict',
      message: 'boom',
    })
  })

  it('returns an ApiError instance', async () => {
    vi.stubGlobal('fetch', vi.fn<typeof fetch>(async () => jsonResponse({ error: 'nope' }, 400)))

    await expect(updateTask('TASK-0001', 'v1', input)).rejects.toBeInstanceOf(ApiError)
  })
})

describe('attachments', () => {
  it('uploads multipart files and returns saved names', async () => {
    const fetchMock = vi.fn<typeof fetch>(async () => jsonResponse({ names: ['shot.png'] }, 201))
    vi.stubGlobal('fetch', fetchMock)

    const file = new File([new Uint8Array([1, 2, 3])], 'shot.png', { type: 'image/png' })
    await expect(uploadAttachments('TASK-0001', [file])).resolves.toEqual(['shot.png'])

    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toBe('/api/tasks/TASK-0001/attachments')
    expect(init?.method).toBe('POST')
    expect(init?.body).toBeInstanceOf(FormData)
  })

  it('deletes an attachment', async () => {
    const fetchMock = vi.fn<typeof fetch>(async () => new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetchMock)

    await expect(deleteAttachment('TASK-0001', 'shot.png')).resolves.toBeUndefined()

    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toBe('/api/tasks/TASK-0001/files/shot.png')
    expect(init?.method).toBe('DELETE')
  })
})

describe('task deletion', () => {
  it('fetches the delete impact and deletes the task', async () => {
    const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
      if (init?.method === 'DELETE') {
        return new Response(null, { status: 204 })
      }
      return jsonResponse({
        references: [{ id: 'TASK-0002', title: 'Child', status: 'todo', field: 'parent' }],
      })
    })
    vi.stubGlobal('fetch', fetchMock)

    await expect(fetchDeleteImpact('TASK-0001')).resolves.toMatchObject({
      references: [{ id: 'TASK-0002', field: 'parent' }],
    })
    await expect(deleteTask('TASK-0001')).resolves.toBeUndefined()

    const urls = fetchMock.mock.calls.map(([url]) => String(url))
    expect(urls).toEqual(['/api/tasks/TASK-0001/delete-impact', '/api/tasks/TASK-0001'])
    expect(fetchMock.mock.calls[1][1]?.method).toBe('DELETE')
  })
})
