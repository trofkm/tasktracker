import { useDroppable } from '@dnd-kit/core'
import { SortableContext, verticalListSortingStrategy } from '@dnd-kit/sortable'
import type { ReactNode } from 'react'
import type { Status, Task } from './types'
import { columnDroppableID, taskSortableID } from './dndIds'
import { TaskCard } from './TaskCard'

interface BoardColumnProps {
  status: Status
  title: string
  tasks: Task[]
  count?: number
  footer?: ReactNode
  disabled: boolean
  highlightedIds: ReadonlySet<string> | null
  onOpenTask: (id: string) => void
  onHoverTask: (id: string | null) => void
  onAddTask: (status: Status) => void
}

export function BoardColumn({
  status,
  title,
  tasks,
  count,
  footer,
  disabled,
  highlightedIds,
  onOpenTask,
  onHoverTask,
  onAddTask,
}: BoardColumnProps) {
  const { setNodeRef } = useDroppable({ id: columnDroppableID(status) })

  return (
    <section ref={setNodeRef} className="column">
      <header className="column-header">
        <h2>{title}</h2>
        <div className="column-actions">
          <span className="count">{count ?? tasks.length}</span>
          <button
            type="button"
            className="add-task"
            aria-label={`Add task to ${title}`}
            onClick={() => onAddTask(status)}
          >
            +
          </button>
        </div>
      </header>

      <SortableContext items={tasks.map(taskSortableID)} strategy={verticalListSortingStrategy}>
        <div className="cards">
          {tasks.length === 0 ? (
            <p className="empty">No tasks</p>
          ) : (
            tasks.map((task) => (
              <TaskCard
                key={taskSortableID(task)}
                task={task}
                disabled={disabled}
                highlighted={highlightedIds?.has(task.id) ?? false}
                dimmed={highlightedIds !== null && !highlightedIds.has(task.id)}
                onOpen={onOpenTask}
                onHover={onHoverTask}
              />
            ))
          )}
        </div>
      </SortableContext>

      {footer ? <div className="column-footer">{footer}</div> : null}
    </section>
  )
}
