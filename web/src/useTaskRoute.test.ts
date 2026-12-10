import { afterEach, describe, expect, it } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { useTaskRoute } from './useTaskRoute'

function setURL(path: string) {
  window.history.replaceState({}, '', path)
}

afterEach(() => {
  setURL('/')
})

describe('useTaskRoute', () => {
  it('reads the task id from the path', () => {
    setURL('/task/TASK-0007')

    const { result } = renderHook(() => useTaskRoute())

    expect(result.current.taskID).toBe('TASK-0007')
  })

  it('keeps the filter query when a task opens and closes', () => {
    setURL('/?q=physics')
    const { result } = renderHook(() => useTaskRoute())

    act(() => result.current.openTask('TASK-0001'))
    expect(window.location.pathname).toBe('/task/TASK-0001')
    expect(window.location.search).toBe('?q=physics')

    act(() => result.current.closeTask())
    expect(window.location.pathname).toBe('/')
    expect(window.location.search).toBe('?q=physics')
  })

  it('follows browser navigation', () => {
    setURL('/')
    const { result } = renderHook(() => useTaskRoute())

    act(() => {
      setURL('/task/TASK-0002')
      window.dispatchEvent(new PopStateEvent('popstate'))
    })

    expect(result.current.taskID).toBe('TASK-0002')
  })
})
