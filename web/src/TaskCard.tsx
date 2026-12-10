import { memo, type KeyboardEventHandler, type PointerEventHandler } from 'react'
import { useSortable } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import type { Task } from './types'
import { taskSortableID } from './dndIds'

interface TaskCardProps {
  task: Task
  disabled: boolean
  highlighted: boolean
  onOpen: (id: string) => void
  onHover: (id: string | null) => void
}

export const TaskCard = memo(function TaskCard({ task, disabled, highlighted, onOpen, onHover }: TaskCardProps) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id: taskSortableID(task),
    disabled,
  })
  const className = ['card', `priority-${task.priority}`, highlighted ? 'related' : ''].filter(Boolean).join(' ')
  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
    opacity: isDragging ? 0.45 : undefined,
  }
  // dnd-kit types listeners loosely; each one is bound to the element that owns it.
  const startPointerDrag = listeners?.onPointerDown as PointerEventHandler<HTMLElement> | undefined
  const startKeyboardDrag = listeners?.onKeyDown as KeyboardEventHandler<HTMLButtonElement> | undefined

  return (
    <article
      ref={setNodeRef}
      style={style}
      className={className}
      // The pointer drag starts anywhere on the card; the handle keeps the
      // keyboard activation and the visible affordance.
      onPointerDown={startPointerDrag}
      onMouseEnter={() => onHover(task.id)}
      onMouseLeave={() => onHover(null)}
    >
      <div className="card-meta">
        <span className="task-id">{task.id}</span>
        <button
          type="button"
          className="drag-handle"
          aria-label={`Move ${task.id}`}
          onClick={(event) => event.stopPropagation()}
          {...attributes}
          onKeyDown={startKeyboardDrag}
        >
          ⋮⋮
        </button>
      </div>

      <CardBody task={task} onOpen={() => onOpen(task.id)} />
    </article>
  )
})

// TaskCardPreview follows the pointer: the sortable item stops moving once the
// drag leaves its column.
export function TaskCardPreview({ task }: { task: Task }) {
  return (
    <article className={`card drag-preview priority-${task.priority}`}>
      <div className="card-meta">
        <span className="task-id">{task.id}</span>
        <span className="drag-handle drag-handle-static" aria-hidden="true">
          ⋮⋮
        </span>
      </div>

      <CardBody task={task} />
    </article>
  )
}

interface CardBodyProps {
  task: Task
  onOpen?: () => void
}

function CardBody({ task, onOpen }: CardBodyProps) {
  const warnings = task.warnings ?? []

  return (
    <div
      className="card-open"
      role={onOpen ? 'button' : undefined}
      tabIndex={onOpen ? 0 : undefined}
      onClick={onOpen}
      onKeyDown={
        onOpen
          ? (event) => {
              if (event.key === 'Enter' || event.key === ' ') {
                event.preventDefault()
                onOpen()
              }
            }
          : undefined
      }
    >
      <h3 className="task-title">{task.title}</h3>
      <span className={`task-type type-${task.type}`}>{task.type}</span>

      {task.labels.length > 0 ? (
        <ul className="labels">
          {task.labels.map((label) => (
            <li key={label}>{label}</li>
          ))}
        </ul>
      ) : null}

      <div className="card-footer">
        {task.blocked ? (
          <span
            className="badge badge-blocked"
            role="img"
            title={`Blocked by ${task.blockedBy.join(', ')}`}
            aria-label={`Blocked by ${task.blockedBy.join(', ')}`}
          >
            🔒
          </span>
        ) : null}
        {task.parent ? (
          <span className="badge badge-parent" title={`Subtask of ${task.parent}`}>
            ↳ {task.parent}
          </span>
        ) : null}
        {task.progress ? (
          <span className="badge badge-progress" title={`${task.progress.done} of ${task.progress.total} subtasks done`}>
            <span className="progress-track">
              <span
                className="progress-fill"
                style={{ width: `${Math.round((task.progress.done / task.progress.total) * 100)}%` }}
              />
            </span>
            {task.progress.done}/{task.progress.total}
          </span>
        ) : null}
        {task.attachments.length > 0 ? (
          <span className="attachments" title="Attachments">
            📎 {task.attachments.length}
          </span>
        ) : null}
        {warnings.length > 0 ? (
          <span className="warning" title={warnings.join('\n')}>
            warning
          </span>
        ) : null}
      </div>
    </div>
  )
}
