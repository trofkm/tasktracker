import { describe, expect, it } from 'vitest'
import { allTasks, dependentIDs, descendantIDs, findTask, matchesTask, moveWarnings } from './relations'
import { makeBoard, makeTask } from './test/fixtures'

describe('task lookup', () => {
  it('flattens every column', () => {
    const board = makeBoard({
      todo: [makeTask({ id: 'TASK-0001', status: 'todo' })],
      done: [makeTask({ id: 'TASK-0002', status: 'done' })],
    })

    expect(allTasks(board).map((task) => task.id)).toEqual(['TASK-0001', 'TASK-0002'])
  })

  it('matches by id and title, case-insensitively', () => {
    const task = makeTask({ id: 'TASK-0007', status: 'todo', title: 'Physics glitch' })

    expect(matchesTask(task, 'task-000')).toBe(true)
    expect(matchesTask(task, 'PHYS')).toBe(true)
    expect(matchesTask(task, 'level')).toBe(false)
    expect(matchesTask(task, '  ')).toBe(false)
  })
})

describe('relation closures', () => {
  const parent = makeTask({ id: 'TASK-0001', status: 'todo', children: ['TASK-0002'] })
  const child = makeTask({ id: 'TASK-0002', status: 'todo', parent: 'TASK-0001', children: ['TASK-0003'] })
  const grandchild = makeTask({ id: 'TASK-0003', status: 'done', parent: 'TASK-0002' })
  const tree = [parent, child, grandchild]

  it('collects descendants transitively', () => {
    expect([...descendantIDs(tree, 'TASK-0001')].sort()).toEqual(['TASK-0002', 'TASK-0003'])
    expect([...descendantIDs(tree, 'TASK-0003')]).toEqual([])
  })

  it('collects dependents through blocks', () => {
    const first = makeTask({ id: 'TASK-0001', status: 'todo', blocks: ['TASK-0002'] })
    const second = makeTask({ id: 'TASK-0002', status: 'todo', blocks: ['TASK-0003'] })
    const third = makeTask({ id: 'TASK-0003', status: 'todo' })

    expect([...dependentIDs([first, second, third], 'TASK-0001')].sort()).toEqual(['TASK-0002', 'TASK-0003'])
  })

  it('finds a task by id', () => {
    expect(findTask(tree, 'TASK-0002')?.id).toBe('TASK-0002')
    expect(findTask(tree, 'TASK-0009')).toBeUndefined()
  })
})

describe('moveWarnings', () => {
  const blocker = makeTask({ id: 'TASK-0002', status: 'in-progress' })
  const blocked = makeTask({ id: 'TASK-0001', status: 'todo', blocked: true, blockedBy: ['TASK-0002'] })
  const backlog = [blocked, blocker]

  it('stays quiet outside in-progress and done', () => {
    expect(moveWarnings(blocked, 'postponed', backlog)).toEqual([])
  })

  it('stays quiet when the status does not change', () => {
    const inProgress = makeTask({ id: 'TASK-0001', status: 'in-progress', blocked: true, blockedBy: ['TASK-0002'] })
    const open = makeTask({ id: 'TASK-0002', status: 'in-progress' })

    expect(moveWarnings(inProgress, 'in-progress', [inProgress, open])).toEqual([])
  })

  it('announces blockers when entering done', () => {
    const warnings = moveWarnings(blocked, 'done', backlog)
    expect(warnings).toHaveLength(1)
    expect(warnings[0]).toContain('TASK-0002 (in-progress)')
  })

  it('announces open subtasks when a parent enters done', () => {
    const child = makeTask({ id: 'TASK-0003', status: 'todo', parent: 'TASK-0001' })
    const parent = makeTask({
      id: 'TASK-0001',
      status: 'in-progress',
      children: ['TASK-0003'],
      progress: { done: 0, total: 1 },
    })

    const warnings = moveWarnings(parent, 'done', [parent, child])
    expect(warnings).toHaveLength(1)
    expect(warnings[0]).toContain('TASK-0003')
  })

  it('stays quiet when every subtask is done', () => {
    const child = makeTask({ id: 'TASK-0003', status: 'done', parent: 'TASK-0001' })
    const parent = makeTask({
      id: 'TASK-0001',
      status: 'in-progress',
      children: ['TASK-0003'],
      progress: { done: 1, total: 1 },
    })

    expect(moveWarnings(parent, 'done', [parent, child])).toEqual([])
  })
})
