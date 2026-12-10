import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { TaskDialog } from './TaskDialog'
import type { Task } from './types'
import { makeTask } from './test/fixtures'

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

interface DialogOptions {
  tasks?: Task[]
  root?: string
  onDeleted?: () => void
}

function renderDialog(onSaved: (task: Task) => void, options: DialogOptions = {}) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <TaskDialog
        mode="edit"
        taskId="TASK-0001"
        tasks={options.tasks ?? []}
        root={options.root}
        onClose={() => {}}
        onSaved={onSaved}
        onDeleted={options.onDeleted}
      />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('TaskDialog create with attachments', () => {
  it('stages a picked file and sends the token with the new task', async () => {
    const saved = makeTask({ id: 'TASK-0009', status: 'todo', title: 'New' })
    const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
      const url = String(input)
      if (url.startsWith('/api/uploads/')) {
        return jsonResponse({ names: ['shot.png'] }, 201)
      }
      if (url === '/api/tasks' && init?.method === 'POST') {
        return jsonResponse(saved, 201)
      }
      return jsonResponse({})
    })
    vi.stubGlobal('fetch', fetchMock)

    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const onSaved = vi.fn()
    render(
      <QueryClientProvider client={queryClient}>
        <TaskDialog mode="create" status="todo" tasks={[]} onClose={() => {}} onSaved={onSaved} />
      </QueryClientProvider>,
    )

    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Title'), 'New')

    const file = new File([new Uint8Array([1, 2, 3])], 'shot.png', { type: 'image/png' })
    const input = document.querySelector('input[type="file"]') as HTMLInputElement
    fireEvent.change(input, { target: { files: [file] } })
    expect(await screen.findByText('shot.png')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(onSaved).toHaveBeenCalled())

    const stageCall = fetchMock.mock.calls.find(([input]) => String(input).startsWith('/api/uploads/'))
    expect(stageCall).toBeTruthy()
    const createCall = fetchMock.mock.calls.find(([input, init]) => String(input) === '/api/tasks' && init?.method === 'POST')
    const payload = JSON.parse(String(createCall?.[1]?.body)) as Record<string, unknown>
    expect(payload).toMatchObject({ title: 'New' })
    expect(String(payload.stage)).toMatch(/^[0-9a-f]{32}$/)
  })

  it('drops a staged file the server already lost', async () => {
    const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
      const url = String(input)
      if (url.startsWith('/api/uploads/') && init?.method === 'DELETE') {
        return jsonResponse({ error: 'task not found', code: 'not_found' }, 404)
      }
      if (url.startsWith('/api/uploads/')) {
        return jsonResponse({ names: ['shot.png'] }, 201)
      }
      return jsonResponse({})
    })
    vi.stubGlobal('fetch', fetchMock)

    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <TaskDialog mode="create" status="todo" tasks={[]} onClose={() => {}} onSaved={() => {}} />
      </QueryClientProvider>,
    )

    const file = new File([new Uint8Array([1])], 'shot.png', { type: 'image/png' })
    const input = document.querySelector('input[type="file"]') as HTMLInputElement
    fireEvent.change(input, { target: { files: [file] } })
    expect(await screen.findByText('shot.png')).toBeInTheDocument()

    await userEvent.setup().click(screen.getByRole('button', { name: 'Delete' }))

    await waitFor(() => expect(screen.queryByText('shot.png')).not.toBeInTheDocument())
  })
})

describe('TaskDialog conflict flow', () => {
  it('retries with the server version on overwrite', async () => {
    const initial = makeTask({ id: 'TASK-0001', status: 'todo', title: 'Original', version: 'v1' })
    const conflict = makeTask({ id: 'TASK-0001', status: 'todo', title: 'Server', version: 'v2' })
    const saved = makeTask({ id: 'TASK-0001', status: 'todo', title: 'Mine', version: 'v3' })

    let patches = 0
    const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
      if (init?.method === 'PATCH') {
        patches += 1
        return patches === 1 ? jsonResponse(conflict, 409) : jsonResponse(saved, 200)
      }
      return jsonResponse(initial)
    })
    vi.stubGlobal('fetch', fetchMock)

    const user = userEvent.setup()
    const onSaved = vi.fn()
    renderDialog(onSaved)

    const title = await screen.findByLabelText('Title')
    await user.clear(title)
    await user.type(title, 'Mine')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByText('This task changed on disk.')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Overwrite mine' }))

    await waitFor(() => expect(onSaved).toHaveBeenCalled())
    expect(onSaved.mock.calls[0][0]).toMatchObject({ version: 'v3' })

    const patchCalls = fetchMock.mock.calls.filter(([, init]) => init?.method === 'PATCH')
    expect(patchCalls).toHaveLength(2)
    expect((patchCalls[1][1]?.headers as Record<string, string>)['If-Match']).toBe('v2')
  })

  it('saves relation edits', async () => {
    const initial = makeTask({
      id: 'TASK-0001',
      status: 'todo',
      parent: 'TASK-0002',
      blockedBy: ['TASK-0003'],
      version: 'v1',
    })
    const parent = makeTask({ id: 'TASK-0002', status: 'todo' })
    const blocker = makeTask({ id: 'TASK-0003', status: 'in-progress' })
    const saved = makeTask({ id: 'TASK-0001', status: 'todo', version: 'v2' })

    const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
      if (init?.method === 'PATCH') {
        return jsonResponse(saved)
      }
      return jsonResponse(initial)
    })
    vi.stubGlobal('fetch', fetchMock)

    const user = userEvent.setup()
    const onSaved = vi.fn()
    renderDialog(onSaved, { tasks: [initial, parent, blocker] })

    await screen.findByLabelText('Title')
    expect(screen.getByRole('button', { name: 'TASK-0002' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Remove blocker TASK-0003' }))
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(onSaved).toHaveBeenCalled())
    const patch = fetchMock.mock.calls.find(([, init]) => init?.method === 'PATCH')
    const body = JSON.parse(String(patch?.[1]?.body)) as Record<string, unknown>
    expect(body).toMatchObject({ parent: 'TASK-0002', blockedBy: [] })
  })

  it('shows the task folder path and copies it', async () => {
    const initial = makeTask({ id: 'TASK-0007', status: 'in-progress', version: 'v1' })
    vi.stubGlobal('fetch', vi.fn<typeof fetch>(async () => jsonResponse(initial)))

    const user = userEvent.setup()
    const writeText = vi.spyOn(navigator.clipboard, 'writeText')
    renderDialog(vi.fn(), { root: '.tasktracker' })

    expect(await screen.findByText('.tasktracker/in-progress/TASK-0007')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Copy path' }))
    expect(writeText).toHaveBeenCalledWith('.tasktracker/in-progress/TASK-0007')
    expect(screen.getByRole('button', { name: 'Copied' })).toBeInTheDocument()
  })

  it('saves on Ctrl+S', async () => {
    const initial = makeTask({ id: 'TASK-0001', status: 'todo', title: 'Original', version: 'v1' })
    const saved = makeTask({ id: 'TASK-0001', status: 'todo', title: 'Mine', version: 'v2' })
    const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
      if (init?.method === 'PATCH') {
        return jsonResponse(saved)
      }
      return jsonResponse(initial)
    })
    vi.stubGlobal('fetch', fetchMock)

    const user = userEvent.setup()
    const onSaved = vi.fn()
    renderDialog(onSaved)

    const title = await screen.findByLabelText('Title')
    await user.clear(title)
    await user.type(title, 'Mine')
    fireEvent.keyDown(document, { key: 's', ctrlKey: true })

    await waitFor(() => expect(onSaved).toHaveBeenCalled())
    expect(fetchMock.mock.calls.some(([, init]) => init?.method === 'PATCH')).toBe(true)
  })

  it('confirms the delete impact before deleting', async () => {
    const initial = makeTask({ id: 'TASK-0001', status: 'todo', version: 'v1' })
    const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
      if (init?.method === 'DELETE') {
        return new Response(null, { status: 204 })
      }
      if (String(input).endsWith('/delete-impact')) {
        return jsonResponse({
          references: [{ id: 'TASK-0002', title: 'Child', status: 'todo', field: 'parent' }],
        })
      }
      return jsonResponse(initial)
    })
    vi.stubGlobal('fetch', fetchMock)
    const confirm = vi.fn(() => true)
    vi.stubGlobal('confirm', confirm)

    const user = userEvent.setup()
    const onDeleted = vi.fn()
    renderDialog(vi.fn(), { tasks: [initial], onDeleted })

    await screen.findByLabelText('Title')
    await user.click(screen.getByRole('button', { name: 'Delete' }))

    await waitFor(() => expect(onDeleted).toHaveBeenCalled())
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining('TASK-0002 (parent)'))
    const deletes = fetchMock.mock.calls.filter(([, init]) => init?.method === 'DELETE')
    expect(deletes).toHaveLength(1)
  })

  it('renders attachment download links and thumbnails', async () => {
    const task = makeTask({
      id: 'TASK-0001',
      status: 'todo',
      version: 'v1',
      attachments: [
        { name: 'shot.png', size: 2048, mime: 'image/png', isImage: true, modTime: '2026-01-01T00:00:00Z' },
      ],
    })
    vi.stubGlobal('fetch', vi.fn<typeof fetch>(async () => jsonResponse(task)))

    renderDialog(vi.fn())

    const link = await screen.findByRole('link', { name: 'Download' })
    expect(link).toHaveAttribute('href', '/api/tasks/TASK-0001/files/shot.png')
    expect(screen.getByRole('img', { name: 'shot.png' })).toBeInTheDocument()
  })
})
