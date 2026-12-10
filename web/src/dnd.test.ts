import { describe, expect, it } from 'vitest'
import { resolveDrop } from './dnd'
import { taskIDFromSortableID, taskSortableID } from './dndIds'
import { makeColumns, makeTask } from './test/fixtures'

describe('sortable ids', () => {
  it('round-trips a task through its sortable id', () => {
    const task = makeTask({ id: 'TASK-0042', status: 'in-progress' })
    expect(taskSortableID(task)).toBe('in-progress:TASK-0042')
    expect(taskIDFromSortableID(taskSortableID(task))).toBe('TASK-0042')
  })

  it('returns null for ids that are not task sortables', () => {
    expect(taskIDFromSortableID('column:todo')).toBe('todo')
    expect(taskIDFromSortableID('nonsense')).toBeNull()
  })
})

describe('resolveDrop', () => {
  it('drops after the target when dragging down in the same column', () => {
    const columns = makeColumns({
      todo: [
        makeTask({ id: 'TASK-0001', status: 'todo' }),
        makeTask({ id: 'TASK-0002', status: 'todo' }),
        makeTask({ id: 'TASK-0003', status: 'todo' }),
      ],
    })

    const result = resolveDrop(columns, 'todo:TASK-0001', 'todo:TASK-0003')

    expect(result).toMatchObject({ id: 'TASK-0001', status: 'todo', beforeId: 'TASK-0003' })
    expect(result?.afterId).toBeUndefined()
  })

  it('drops before the target when dragging up', () => {
    const columns = makeColumns({
      todo: [
        makeTask({ id: 'TASK-0001', status: 'todo' }),
        makeTask({ id: 'TASK-0002', status: 'todo' }),
        makeTask({ id: 'TASK-0003', status: 'todo' }),
      ],
    })

    const result = resolveDrop(columns, 'todo:TASK-0003', 'todo:TASK-0001')

    expect(result).toMatchObject({ id: 'TASK-0003', status: 'todo', afterId: 'TASK-0001' })
    expect(result?.beforeId).toBeUndefined()
  })

  it('drops before the target in another column', () => {
    const columns = makeColumns({
      todo: [makeTask({ id: 'TASK-0001', status: 'todo' })],
      done: [
        makeTask({ id: 'TASK-0004', status: 'done' }),
        makeTask({ id: 'TASK-0005', status: 'done' }),
      ],
    })

    const result = resolveDrop(columns, 'todo:TASK-0001', 'done:TASK-0004')

    expect(result).toMatchObject({ id: 'TASK-0001', status: 'done', afterId: 'TASK-0004' })
    expect(result?.beforeId).toBeUndefined()
  })

  it('appends to an empty column', () => {
    const columns = makeColumns({ todo: [makeTask({ id: 'TASK-0001', status: 'todo' })] })

    const result = resolveDrop(columns, 'todo:TASK-0001', 'column:done')

    expect(result).toMatchObject({ id: 'TASK-0001', status: 'done' })
    expect(result?.beforeId).toBeUndefined()
    expect(result?.afterId).toBeUndefined()
  })

  it('appends to a non-empty column when dropped on the column', () => {
    const columns = makeColumns({
      todo: [
        makeTask({ id: 'TASK-0001', status: 'todo' }),
        makeTask({ id: 'TASK-0002', status: 'todo' }),
      ],
    })

    const result = resolveDrop(columns, 'todo:TASK-0001', 'column:todo')

    expect(result).toMatchObject({ id: 'TASK-0001', status: 'todo', beforeId: 'TASK-0002' })
    expect(result?.afterId).toBeUndefined()
  })

  it('ignores dropping onto itself', () => {
    const columns = makeColumns({ todo: [makeTask({ id: 'TASK-0001', status: 'todo' })] })

    expect(resolveDrop(columns, 'todo:TASK-0001', 'todo:TASK-0001')).toBeNull()
  })

  it('ignores unknown targets', () => {
    const columns = makeColumns({ todo: [makeTask({ id: 'TASK-0001', status: 'todo' })] })

    expect(resolveDrop(columns, 'todo:TASK-0001', 'done:TASK-9999')).toBeNull()
  })

  it('keeps duplicate ids in different columns apart', () => {
    const columns = makeColumns({
      todo: [makeTask({ id: 'TASK-0001', status: 'todo', title: 'todo copy' })],
      done: [makeTask({ id: 'TASK-0001', status: 'done', title: 'done copy' })],
    })

    const result = resolveDrop(columns, 'todo:TASK-0001', 'done:TASK-0001')

    expect(result).toMatchObject({ id: 'TASK-0001', status: 'done' })
  })
})
