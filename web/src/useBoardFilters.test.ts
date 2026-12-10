import { afterEach, describe, expect, it } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { useBoardFilters } from './useBoardFilters'

function setURL(path: string) {
  window.history.replaceState({}, '', path)
}

afterEach(() => {
  setURL('/')
})

describe('useBoardFilters', () => {
  it('restores the filter from the URL', () => {
    setURL('/?q=old&ready=1')

    const { result } = renderHook(() => useBoardFilters())

    expect(result.current.filter).toMatchObject({ text: 'old', ready: true })
  })

  it('mirrors edits into the URL and keeps unrelated parameters', () => {
    setURL('/?q=old&foo=bar')
    const { result } = renderHook(() => useBoardFilters())

    act(() => result.current.update({ type: 'bug' }))

    const query = new URLSearchParams(window.location.search)
    expect(query.get('q')).toBe('old')
    expect(query.get('type')).toBe('bug')
    expect(query.get('foo')).toBe('bar')
  })

  it('drops empty values from the URL', () => {
    setURL('/?type=bug')
    const { result } = renderHook(() => useBoardFilters())

    act(() => result.current.clear())

    expect(window.location.search).toBe('')
  })

  it('restores state on popstate', () => {
    const { result } = renderHook(() => useBoardFilters())

    act(() => {
      setURL('/?q=new&ready=1')
      window.dispatchEvent(new PopStateEvent('popstate'))
    })

    expect(result.current.filter).toMatchObject({ text: 'new', ready: true })
  })
})
