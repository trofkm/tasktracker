import { useId, useMemo, useState } from 'react'
import { matchesTask } from './relations'
import type { Task } from './types'

const MAX_MATCHES = 8

interface TaskPickerProps {
  label: string
  tasks: readonly Task[]
  exclude: ReadonlySet<string>
  onPick: (task: Task) => void
}

export function TaskPicker({ label, tasks, exclude, onPick }: TaskPickerProps) {
  const inputID = useId()
  const [query, setQuery] = useState('')

  const matches = useMemo(() => {
    if (query.trim() === '') {
      return []
    }
    return tasks.filter((task) => !exclude.has(task.id) && matchesTask(task, query)).slice(0, MAX_MATCHES)
  }, [query, tasks, exclude])

  return (
    <div className="task-picker">
      <label htmlFor={inputID}>{label}</label>
      <div className="task-picker-field">
        <input
          id={inputID}
          value={query}
          placeholder="Search by ID or title"
          onChange={(event) => setQuery(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              event.preventDefault()
            }
          }}
        />
        {matches.length > 0 ? (
          <ul className="picker-results">
            {matches.map((task) => (
              <li key={task.id}>
                <button
                  type="button"
                  onClick={() => {
                    onPick(task)
                    setQuery('')
                  }}
                >
                  <span className="picker-id">{task.id}</span>
                  <span className="picker-title">{task.title}</span>
                  <span className="picker-status">{task.status}</span>
                </button>
              </li>
            ))}
          </ul>
        ) : null}
      </div>
    </div>
  )
}
