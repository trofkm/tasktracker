import { describe, expect, it } from 'vitest'
import { applyDelete, applyUpsert } from './boardCache'
import { makeBoard, makeTask } from './test/fixtures'
import type { Task } from './types'

describe('applyUpsert', () => {
  it('inserts a new task in order', () => {
    const board = makeBoard({
      todo: [
        makeTask({ id: 'TASK-0001', status: 'todo', order: 1000 }),
        makeTask({ id: 'TASK-0003', status: 'todo', order: 3000 }),
      ],
    })

    const next = applyUpsert(board, makeTask({ id: 'TASK-0002', status: 'todo', order: 2000 }))

    expect(next.columns.todo.map((task) => task.id)).toEqual(['TASK-0001', 'TASK-0002', 'TASK-0003'])
    expect(board.columns.todo).toHaveLength(2)
  })

  it('keeps tasks without an explicit order at the end', () => {
    const board = makeBoard({})

    const withUnordered = applyUpsert(board, makeTask({ id: 'TASK-0001', status: 'todo', hasOrder: false }))
    const next = applyUpsert(withUnordered, makeTask({ id: 'TASK-0002', status: 'todo', order: 1000 }))

    expect(next.columns.todo.map((task) => task.id)).toEqual(['TASK-0002', 'TASK-0001'])
  })

  it('replaces an edited task without duplicating it', () => {
    const board = makeBoard({
      todo: [makeTask({ id: 'TASK-0001', status: 'todo', order: 1000, title: 'Old' })],
    })

    const next = applyUpsert(board, makeTask({ id: 'TASK-0001', status: 'todo', order: 1000, title: 'New' }))

    expect(next.columns.todo).toHaveLength(1)
    expect(next.columns.todo[0].title).toBe('New')
  })

  it('moves a task between columns when its status changed', () => {
    const board = makeBoard({
      todo: [makeTask({ id: 'TASK-0001', status: 'todo', order: 1000 })],
      done: [makeTask({ id: 'TASK-0002', status: 'done', order: 500 })],
    })

    const next = applyUpsert(board, makeTask({ id: 'TASK-0001', status: 'done', order: 2000 }))

    expect(next.columns.todo).toHaveLength(0)
    expect(next.columns.done.map((task) => task.id)).toEqual(['TASK-0002', 'TASK-0001'])
  })

  it('ignores an unknown status', () => {
    const board = makeBoard({})
    const task = { ...makeTask({ id: 'TASK-0001', status: 'todo' }), status: 'bogus' } as unknown as Task

    expect(applyUpsert(board, task)).toBe(board)
  })
})

describe('applyDelete', () => {
  it('removes the task from its column', () => {
    const board = makeBoard({
      todo: [
        makeTask({ id: 'TASK-0001', status: 'todo' }),
        makeTask({ id: 'TASK-0002', status: 'todo' }),
      ],
    })

    const next = applyDelete(board, 'TASK-0001')

    expect(next.columns.todo.map((task) => task.id)).toEqual(['TASK-0002'])
    expect(board.columns.todo).toHaveLength(2)
  })
})
