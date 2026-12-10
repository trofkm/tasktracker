import { afterEach, describe, expect, it, vi } from 'vitest'
import { QueryClient } from '@tanstack/react-query'
import { attachEventStream } from './events'
import { boardQueryKey } from './boardCache'
import { makeBoard, makeTask } from './test/fixtures'
import type { Board } from './types'

class FakeEventSource {
  static instances: FakeEventSource[] = []

  readonly url: string
  closed = false
  private readonly listeners = new Map<string, (event: MessageEvent) => void>()

  constructor(url: string) {
    this.url = url
    FakeEventSource.instances.push(this)
  }

  addEventListener(type: string, listener: (event: MessageEvent) => void) {
    this.listeners.set(type, listener)
  }

  close() {
    this.closed = true
  }

  emit(type: string, data = '{}') {
    this.listeners.get(type)?.(new MessageEvent(type, { data }))
  }
}

function setup() {
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)

  const client = new QueryClient()
  const board: Board = makeBoard({
    todo: [makeTask({ id: 'TASK-0001', status: 'todo', order: 1000 })],
  })
  client.setQueryData(boardQueryKey, board)
  const detach = attachEventStream(client)

  return { client, board, source: FakeEventSource.instances[0], detach }
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('attachEventStream', () => {
  it('subscribes to the events endpoint', () => {
    const { source } = setup()
    expect(source.url).toBe('/api/events')
  })

  it('merges an upserted task into the board cache', () => {
    const { client, source } = setup()

    source.emit('task.upserted', JSON.stringify(makeTask({ id: 'TASK-0002', status: 'todo', order: 2000 })))

    const board = client.getQueryData<Board>(boardQueryKey)
    expect(board?.columns.todo.map((task) => task.id)).toEqual(['TASK-0001', 'TASK-0002'])
  })

  it('removes a deleted task from the board cache', () => {
    const { client, source } = setup()

    source.emit('task.deleted', JSON.stringify({ id: 'TASK-0001' }))

    const board = client.getQueryData<Board>(boardQueryKey)
    expect(board?.columns.todo).toHaveLength(0)
  })

  it('refetches the board on board.reload and on reconnect', () => {
    const { client, source } = setup()
    const state = () => client.getQueryState(boardQueryKey)?.isInvalidated

    client.getQueryCache().find({ queryKey: boardQueryKey })?.setState({ isInvalidated: false })
    source.emit('board.reload')
    expect(state()).toBe(true)

    client.getQueryCache().find({ queryKey: boardQueryKey })?.setState({ isInvalidated: false })
    source.emit('open')
    expect(state()).toBe(true)
  })

  it('ignores malformed payloads', () => {
    const { client, board, source } = setup()

    source.emit('task.upserted', 'not json')
    source.emit('task.deleted', '{"id":42}')

    expect(client.getQueryData(boardQueryKey)).toBe(board)
  })

  it('closes the stream on detach', () => {
    const { source, detach } = setup()
    detach()
    expect(source.closed).toBe(true)
  })
})
