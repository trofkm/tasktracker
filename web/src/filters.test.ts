import { describe, expect, it } from 'vitest'
import { emptyFilter, filterParams, filterTasks, isFilterActive, labelsOf, parseFilter } from './filters'
import { makeTask } from './test/fixtures'

const tasks = [
  makeTask({
    id: 'TASK-0001',
    status: 'todo',
    title: 'Physics glitch',
    type: 'bug',
    priority: 'high',
    labels: ['physics', 'level-2'],
  }),
  makeTask({
    id: 'TASK-0002',
    status: 'todo',
    title: 'Menu polish',
    type: 'task',
    priority: 'low',
    labels: ['ui'],
    parent: 'TASK-0001',
  }),
  makeTask({
    id: 'TASK-0003',
    status: 'todo',
    title: 'Blocked work',
    type: 'feature',
    priority: 'high',
    blocked: true,
    blockedBy: ['TASK-0002'],
  }),
]

function ids(list: readonly { id: string }[]): string[] {
  return list.map((task) => task.id)
}

describe('filterTasks', () => {
  it('returns everything without a filter', () => {
    expect(ids(filterTasks(tasks, emptyFilter))).toEqual(['TASK-0001', 'TASK-0002', 'TASK-0003'])
  })

  it('matches text against the id and the title', () => {
    expect(ids(filterTasks(tasks, { ...emptyFilter, text: 'physics' }))).toEqual(['TASK-0001'])
    expect(ids(filterTasks(tasks, { ...emptyFilter, text: '0002' }))).toEqual(['TASK-0002'])
    expect(filterTasks(tasks, { ...emptyFilter, text: '  ' })).toHaveLength(3)
  })

  it('filters by type, priority and label', () => {
    expect(ids(filterTasks(tasks, { ...emptyFilter, type: 'bug' }))).toEqual(['TASK-0001'])
    expect(ids(filterTasks(tasks, { ...emptyFilter, priority: 'high' }))).toEqual(['TASK-0001', 'TASK-0003'])
    expect(ids(filterTasks(tasks, { ...emptyFilter, label: 'ui' }))).toEqual(['TASK-0002'])
  })

  it('keeps only tasks ready to work', () => {
    expect(ids(filterTasks(tasks, { ...emptyFilter, ready: true }))).toEqual(['TASK-0001', 'TASK-0002'])
  })

  it('keeps direct subtasks of a task', () => {
    expect(ids(filterTasks(tasks, { ...emptyFilter, parent: 'TASK-0001' }))).toEqual(['TASK-0002'])
  })

  it('combines conditions', () => {
    expect(ids(filterTasks(tasks, { ...emptyFilter, type: 'feature', priority: 'high', ready: false }))).toEqual([
      'TASK-0003',
    ])
    expect(filterTasks(tasks, { ...emptyFilter, text: 'menu', priority: 'high' })).toHaveLength(0)
  })
})

describe('filter metadata', () => {
  it('detects an active filter', () => {
    expect(isFilterActive(emptyFilter)).toBe(false)
    expect(isFilterActive({ ...emptyFilter, text: '   ' })).toBe(false)
    expect(isFilterActive({ ...emptyFilter, ready: true })).toBe(true)
    expect(isFilterActive({ ...emptyFilter, parent: 'TASK-0001' })).toBe(true)
  })

  it('collects labels once, sorted', () => {
    expect(labelsOf(tasks)).toEqual(['level-2', 'physics', 'ui'])
  })
})

describe('URL encoding', () => {
  it('round-trips every field', () => {
    const filter = {
      text: 'glitch',
      type: 'bug',
      priority: 'high',
      label: 'physics',
      ready: true,
      parent: 'TASK-0001',
    }

    const search = filterParams(filter).toString()
    expect(search).toContain('q=glitch')
    expect(parseFilter(`?${search}`)).toEqual(filter)
  })

  it('omits empty values and ignores unknown params', () => {
    const search = filterParams(emptyFilter).toString()
    expect(search).toBe('')
    expect(parseFilter('?foo=bar&ready=0')).toEqual(emptyFilter)
  })
})
