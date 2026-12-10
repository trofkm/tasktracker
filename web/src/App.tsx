import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  DndContext,
  DragOverlay,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import { sortableKeyboardCoordinates } from '@dnd-kit/sortable'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { Status, Task } from './types'
import { fetchBoard, moveTask, type MoveTaskInput } from './api'
import { boardQueryKey } from './boardCache'
import { BoardColumn } from './BoardColumn'
import { attachEventStream } from './events'
import { FilterBar } from './FilterBar'
import { filterTasks } from './filters'
import { allTasks, findTask, moveWarnings } from './relations'
import { boardCollision, resolveDrop } from './dnd'
import { taskIDFromSortableID } from './dndIds'
import { TaskCardPreview } from './TaskCard'
import { TaskDialog } from './TaskDialog'
import { TASK_STATUSES } from './taskFields'
import { useBoardFilters } from './useBoardFilters'
import { useTaskRoute } from './useTaskRoute'

const COLUMN_TITLES: Record<Status, string> = {
  backlog: 'Backlog',
  todo: 'Todo',
  'in-progress': 'In progress',
  done: 'Done',
  postponed: 'Postponed',
}

const COLUMNS: ReadonlyArray<{ status: Status; title: string }> = TASK_STATUSES.map((status) => ({
  status,
  title: COLUMN_TITLES[status],
}))

const DONE_LIMIT = 50

export function App() {
  const queryClient = useQueryClient()
  const board = useQuery({ queryKey: boardQueryKey, queryFn: fetchBoard })
  const { taskID, openTask, closeTask } = useTaskRoute()
  const { filter, update: updateFilter, clear: clearFilters } = useBoardFilters()
  const filterRef = useRef<HTMLInputElement>(null)
  const [createStatus, setCreateStatus] = useState<Status | null>(null)
  const [createParent, setCreateParent] = useState<string | null>(null)
  const [hoveredId, setHoveredId] = useState<string | null>(null)
  const [showAllDone, setShowAllDone] = useState(false)
  const [draggingID, setDraggingID] = useState<string | null>(null)

  useEffect(() => attachEventStream(queryClient), [queryClient])

  const tasks = useMemo(() => (board.data ? allTasks(board.data) : []), [board.data])

  // External deletion must not leave the dialog open over a board without the card.
  useEffect(() => {
    if (taskID === null || !board.data) {
      return
    }
    if (!findTask(tasks, taskID)) {
      closeTask()
    }
  }, [taskID, board.data, tasks, closeTask])

  const filteredColumns = useMemo(() => {
    if (!board.data) {
      return null
    }
    const result = {} as Record<Status, Task[]>
    for (const column of COLUMNS) {
      result[column.status] = filterTasks(board.data.columns[column.status] ?? [], filter)
    }
    return result
  }, [board.data, filter])

  const visibleDone = useMemo(() => {
    if (!filteredColumns) {
      return []
    }
    return showAllDone ? filteredColumns.done : filteredColumns.done.slice(-DONE_LIMIT)
  }, [filteredColumns, showAllDone])

  const openCreate = useCallback((status: Status) => {
    setCreateParent(null)
    setCreateStatus(status)
  }, [])

  // Relation highlighting is noise while the pointer scans columns during a drag.
  const handleHoverTask = useCallback(
    (id: string | null) => {
      if (draggingID === null) {
        setHoveredId(id)
      }
    },
    [draggingID],
  )

  const highlightedIds = useMemo(() => {
    if (!hoveredId) {
      return null
    }
    const hovered = findTask(tasks, hoveredId)
    if (!hovered) {
      return null
    }
    const ids = new Set<string>([hovered.id, ...hovered.blockedBy, ...hovered.blocks, ...hovered.children])
    if (hovered.parent) {
      ids.add(hovered.parent)
    }
    return ids
  }, [hoveredId, tasks])

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.metaKey || event.ctrlKey || event.altKey) {
        return
      }
      const target = event.target as HTMLElement | null
      if (target?.closest('input, textarea, select, [contenteditable="true"]')) {
        return
      }
      if (taskID !== null || createStatus !== null) {
        return
      }
      if (event.key === 'n') {
        event.preventDefault()
        openCreate('todo')
        return
      }
      if (event.key === '/') {
        event.preventDefault()
        filterRef.current?.focus()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [taskID, createStatus, openCreate])

  const move = useMutation({
    mutationFn: ({ id, input }: { id: string; input: MoveTaskInput }) => moveTask(id, input),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: boardQueryKey })
    },
  })

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )

  const handleDragEnd = (event: DragEndEvent) => {
    setDraggingID(null)
    if (!board.data) {
      return
    }
    const { active, over } = event
    if (!over) {
      return
    }
    const drop = resolveDrop(board.data.columns, String(active.id), String(over.id))
    if (!drop) {
      return
    }
    const moved = findTask(tasks, drop.id)
    if (!moved) {
      return
    }
    const warnings = moveWarnings(moved, drop.status, tasks)
    if (warnings.length > 0 && !window.confirm(`${warnings.join('\n\n')}\n\nMove anyway?`)) {
      return
    }
    move.mutate({
      id: drop.id,
      input: { status: drop.status, beforeId: drop.beforeId, afterId: drop.afterId },
    })
  }

  const closeCreate = useCallback(() => {
    setCreateStatus(null)
    setCreateParent(null)
  }, [])

  const startSubtask = useCallback(
    (parentId: string) => {
      closeTask()
      setCreateStatus('todo')
      setCreateParent(parentId)
    },
    [closeTask],
  )

  const handleSaved = useCallback(
    (task: Task) => {
      void queryClient.invalidateQueries({ queryKey: boardQueryKey })
      void queryClient.invalidateQueries({ queryKey: ['task', task.id] })
      setCreateStatus(null)
      setCreateParent(null)
      closeTask()
    },
    [queryClient, closeTask],
  )

  const handleDeleted = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: boardQueryKey })
    closeTask()
  }, [queryClient, closeTask])

  const data = board.data
  if (!data) {
    if (board.isError) {
      return <p className="state state-error">Could not load the board: {board.error.message}</p>
    }
    return <p className="state">Loading…</p>
  }

  const columns = filteredColumns ?? data.columns
  const draggingTask = draggingID ? findTask(tasks, draggingID) : null

  return (
    <>
      {board.isError ? <p className="board-error">Could not refresh the board: {board.error.message}</p> : null}

      <DndContext
        sensors={sensors}
        collisionDetection={boardCollision}
        onDragStart={({ active }) => {
          setHoveredId(null)
          setDraggingID(taskIDFromSortableID(String(active.id)))
        }}
        onDragCancel={() => setDraggingID(null)}
        onDragEnd={handleDragEnd}
      >
        <main
          className="board"
          style={{ gridTemplateColumns: `repeat(${TASK_STATUSES.length}, minmax(220px, 1fr))` }}
        >
          <FilterBar
            filter={filter}
            tasks={tasks}
            inputRef={filterRef}
            onChange={updateFilter}
            onClear={clearFilters}
          />

          {COLUMNS.map((column) => {
            const matches = columns[column.status] ?? []
            const visible = column.status === 'done' ? visibleDone : matches
            return (
              <BoardColumn
                key={column.status}
                status={column.status}
                title={column.title}
                tasks={visible}
                count={matches.length}
                footer={
                  column.status === 'done' && matches.length > DONE_LIMIT ? (
                    <button type="button" className="show-all" onClick={() => setShowAllDone((current) => !current)}>
                      {showAllDone ? 'Show less' : `Show all ${matches.length}`}
                    </button>
                  ) : null
                }
                disabled={move.isPending}
                highlightedIds={highlightedIds}
                onOpenTask={openTask}
                onHoverTask={handleHoverTask}
                onAddTask={openCreate}
              />
            )
          })}

          {data.warnings && data.warnings.length > 0 ? (
            <aside className="warnings">
              <h2>Warnings</h2>
              <ul>
                {data.warnings.map((warning) => (
                  <li key={warning}>{warning}</li>
                ))}
              </ul>
            </aside>
          ) : null}
        </main>

        <DragOverlay dropAnimation={null}>
          {draggingTask ? <TaskCardPreview task={draggingTask} /> : null}
        </DragOverlay>
      </DndContext>

      {move.isError ? <p className="move-error">Could not move the task: {move.error.message}</p> : null}

      {createStatus ? (
        <TaskDialog
          mode="create"
          status={createStatus}
          parent={createParent ?? undefined}
          tasks={tasks}
          onClose={closeCreate}
          onSaved={handleSaved}
        />
      ) : null}

      {taskID ? (
        <TaskDialog
          mode="edit"
          taskId={taskID}
          tasks={tasks}
          root={data.root}
          onClose={closeTask}
          onSaved={handleSaved}
          onOpenTask={openTask}
          onCreateSubtask={startSubtask}
          onDeleted={handleDeleted}
        />
      ) : null}
    </>
  )
}
