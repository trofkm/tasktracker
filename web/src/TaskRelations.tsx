import { useMemo } from 'react'
import { dependentIDs, descendantIDs, findTask } from './relations'
import { TaskPicker } from './TaskPicker'
import type { Task } from './types'

interface TaskRelationsProps {
  tasks: Task[]
  task?: Task
  parent: string
  blockedBy: string[]
  onParentChange: (id: string) => void
  onBlockedByChange: (ids: string[]) => void
  onOpenTask?: (id: string) => void
  onCreateSubtask?: (parentId: string) => void
}

export function TaskRelations({
  tasks,
  task,
  parent,
  blockedBy,
  onParentChange,
  onBlockedByChange,
  onOpenTask,
  onCreateSubtask,
}: TaskRelationsProps) {
  const selfID = task?.id

  const parentExclusions = useMemo(() => {
    if (!selfID) {
      return new Set<string>()
    }
    const excluded = descendantIDs(tasks, selfID)
    excluded.add(selfID)
    excluded.add(parent)
    return excluded
  }, [tasks, selfID, parent])

  const blockerExclusions = useMemo(() => {
    if (!selfID) {
      return new Set<string>()
    }
    const excluded = dependentIDs(tasks, selfID)
    excluded.add(selfID)
    for (const id of blockedBy) {
      excluded.add(id)
    }
    return excluded
  }, [tasks, selfID, blockedBy])

  return (
    <section className="relations">
      <div className="field-heading">
        <span>Relations</span>
      </div>

      <div className="relation-row">
        <span className="relation-label">Parent</span>
        {parent ? (
          <span className="relation-chip">
            <button
              type="button"
              className="relation-link"
              onClick={() => onOpenTask?.(parent)}
              disabled={!onOpenTask}
            >
              {parent}
            </button>
            <button type="button" aria-label="Clear parent" onClick={() => onParentChange('')}>
              ×
            </button>
          </span>
        ) : (
          <span className="relation-empty">none</span>
        )}
        <TaskPicker
          label="Set parent"
          tasks={tasks}
          exclude={parentExclusions}
          onPick={(picked) => onParentChange(picked.id)}
        />
      </div>

      <div className="relation-row">
        <span className="relation-label">Blocked by</span>
        {blockedBy.length === 0 ? (
          <span className="relation-empty">none</span>
        ) : (
          <ul className="relation-list">
            {blockedBy.map((id) => {
              const blocker = findTask(tasks, id)
              return (
                <li key={id} className="relation-chip">
                  <button
                    type="button"
                    className="relation-link"
                    onClick={() => onOpenTask?.(id)}
                    disabled={!onOpenTask}
                  >
                    {id}
                  </button>
                  <span className="relation-status">{blocker ? blocker.status : 'missing'}</span>
                  <button
                    type="button"
                    aria-label={`Remove blocker ${id}`}
                    onClick={() => onBlockedByChange(blockedBy.filter((blocked) => blocked !== id))}
                  >
                    ×
                  </button>
                </li>
              )
            })}
          </ul>
        )}
        <TaskPicker
          label="Add blocker"
          tasks={tasks}
          exclude={blockerExclusions}
          onPick={(picked) => onBlockedByChange([...blockedBy, picked.id])}
        />
      </div>

      {task ? (
        <>
          <div className="relation-row">
            <span className="relation-label">Blocks</span>
            {task.blocks.length === 0 ? (
              <span className="relation-empty">none</span>
            ) : (
              <ul className="relation-list">
                {task.blocks.map((id) => (
                  <li key={id}>
                    <button
                      type="button"
                      className="relation-link"
                      onClick={() => onOpenTask?.(id)}
                      disabled={!onOpenTask}
                    >
                      {id}
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>

          <div className="relation-row">
            <span className="relation-label">Subtasks</span>
            {task.children.length === 0 ? (
              <span className="relation-empty">none</span>
            ) : (
              <ul className="relation-list">
                {task.children.map((id) => (
                  <li key={id}>
                    <button
                      type="button"
                      className="relation-link"
                      onClick={() => onOpenTask?.(id)}
                      disabled={!onOpenTask}
                    >
                      {id}
                    </button>
                  </li>
                ))}
              </ul>
            )}
            {onCreateSubtask ? (
              <button type="button" className="link-button" onClick={() => onCreateSubtask(task.id)}>
                Create subtask
              </button>
            ) : null}
          </div>
        </>
      ) : null}
    </section>
  )
}
