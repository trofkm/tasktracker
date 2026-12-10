import { describe, expect, it } from 'vitest'
import type { CollisionDetection } from '@dnd-kit/core'
import { boardCollision, resolveDrop } from './dnd'
import { statusOfDroppableID, taskIDFromSortableID, taskSortableID } from './dndIds'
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

interface Box {
  x: number
  y: number
  width: number
  height: number
}

type CollisionArgs = Parameters<CollisionDetection>[0]

// collisionArgs mirrors @dnd-kit's CollisionDetection contract with plain rects;
// after a dnd-kit upgrade, re-check a real drag in the browser.
function collisionArgs(
  pointer: { x: number; y: number },
  activeID: string,
  dragged: Box,
  boxes: Record<string, Box>,
): CollisionArgs {
  const toRect = (box: Box) => ({
    left: box.x,
    top: box.y,
    right: box.x + box.width,
    bottom: box.y + box.height,
    width: box.width,
    height: box.height,
  })
  return {
    active: { id: activeID },
    collisionRect: toRect(dragged),
    droppableRects: new Map(Object.entries(boxes).map(([id, box]) => [id, toRect(box)])),
    droppableContainers: Object.keys(boxes).map((id) => ({ id })),
    pointerCoordinates: pointer,
  } as unknown as CollisionArgs
}

describe('boardCollision', () => {
  // The dragged card hangs left of the pointer (the handle is on its right).
  const dragged: Box = { x: 200, y: 500, width: 250, height: 100 }
  const boxes: Record<string, Box> = {
    'column:todo': { x: 0, y: 100, width: 300, height: 700 },
    'todo:TASK-0001': { x: 20, y: 380, width: 250, height: 100 },
    'todo:TASK-0009': { x: 20, y: 500, width: 250, height: 100 },
    // Empty column: only the header and the "No tasks" line.
    'column:in-progress': { x: 316, y: 100, width: 300, height: 120 },
  }

  it('targets the column whose lane is under the pointer, below its content', () => {
    const collisions = boardCollision(collisionArgs({ x: 440, y: 700 }, 'todo:TASK-0001', dragged, boxes))

    expect(String(collisions[0].id)).toBe('column:in-progress')
  })

  it('prefers the card under the pointer inside that column', () => {
    const withCard = { ...boxes, 'in-progress:TASK-0002': { x: 340, y: 500, width: 250, height: 100 } }
    const collisions = boardCollision(collisionArgs({ x: 440, y: 550 }, 'todo:TASK-0001', dragged, withCard))

    expect(String(collisions[0].id)).toBe('in-progress:TASK-0002')
  })

  it('picks the nearest lane when the pointer sits between columns', () => {
    const collisions = boardCollision(collisionArgs({ x: 312, y: 550 }, 'todo:TASK-0001', dragged, boxes))

    expect(String(collisions[0].id)).toBe('column:in-progress')
  })

  it('falls back to corner distance above the columns', () => {
    const collisions = boardCollision(collisionArgs({ x: 440, y: 50 }, 'todo:TASK-0001', dragged, boxes))

    expect(String(collisions[0].id)).toBe('todo:TASK-0009')
  })
})

describe('statusOfDroppableID', () => {
  it('maps columns and cards to their status', () => {
    expect(statusOfDroppableID('column:backlog')).toBe('backlog')
    expect(statusOfDroppableID('in-progress:TASK-0042')).toBe('in-progress')
  })

  it('returns null for unknown ids', () => {
    expect(statusOfDroppableID('nonsense')).toBeNull()
  })
})
