import type { RefObject } from 'react'
import { isFilterActive, labelsOf, type BoardFilter } from './filters'
import { Select } from './Select'
import { TaskPicker } from './TaskPicker'
import { TASK_PRIORITIES, TASK_TYPES } from './taskFields'
import type { Task } from './types'

const NO_EXCLUSIONS: ReadonlySet<string> = new Set()

const ANY_TYPE = { value: '', label: 'Any type' }
const ANY_PRIORITY = { value: '', label: 'Any priority' }
const ANY_LABEL = { value: '', label: 'Any label' }

const TYPE_OPTIONS = [ANY_TYPE, ...TASK_TYPES.map((type) => ({ value: type, label: type }))]
const PRIORITY_OPTIONS = [ANY_PRIORITY, ...TASK_PRIORITIES.map((priority) => ({ value: priority, label: priority }))]

interface FilterBarProps {
  filter: BoardFilter
  tasks: Task[]
  inputRef: RefObject<HTMLInputElement | null>
  onChange: (patch: Partial<BoardFilter>) => void
  onClear: () => void
}

export function FilterBar({ filter, tasks, inputRef, onChange, onClear }: FilterBarProps) {
  const labelOptions = [ANY_LABEL, ...labelsOf(tasks).map((label) => ({ value: label, label }))]
  if (filter.label !== '' && !labelOptions.some((option) => option.value === filter.label)) {
    labelOptions.push({ value: filter.label, label: filter.label })
  }

  return (
    <div className="filters" role="search">
      <input
        ref={inputRef}
        className="filter-text"
        value={filter.text}
        placeholder="Filter by text"
        aria-label="Filter by text"
        onChange={(event) => onChange({ text: event.target.value })}
      />

      <Select
        value={filter.type}
        options={TYPE_OPTIONS}
        ariaLabel="Filter by type"
        onChange={(type) => onChange({ type })}
      />

      <Select
        value={filter.priority}
        options={PRIORITY_OPTIONS}
        ariaLabel="Filter by priority"
        onChange={(priority) => onChange({ priority })}
      />

      <Select
        value={filter.label}
        options={labelOptions}
        ariaLabel="Filter by label"
        onChange={(label) => onChange({ label })}
      />

      <label className="filter-check">
        <input
          type="checkbox"
          checked={filter.ready}
          onChange={(event) => onChange({ ready: event.target.checked })}
        />
        Ready to work
      </label>

      <div className="filter-parent">
        {filter.parent ? (
          <span className="relation-chip">
            {filter.parent}
            <button type="button" aria-label="Clear subtask filter" onClick={() => onChange({ parent: '' })}>
              ×
            </button>
          </span>
        ) : null}
        <TaskPicker label="Subtasks of" tasks={tasks} exclude={NO_EXCLUSIONS} onPick={(task) => onChange({ parent: task.id })} />
      </div>

      {isFilterActive(filter) ? (
        <button type="button" className="clear-filters" onClick={onClear}>
          Clear
        </button>
      ) : null}
    </div>
  )
}
