import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type ClipboardEvent,
  type DragEvent,
} from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import ReactMarkdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import type { Attachment, Status, Task } from './types'
import {
  ApiError,
  attachmentURL,
  createTask,
  deleteAttachment,
  deleteStagedAttachment,
  deleteTask,
  fetchDeleteImpact,
  fetchTask,
  stageAttachments,
  stagedAttachmentURL,
  updateTask,
  uploadAttachments,
  type CreateTaskInput,
  type UpdateTaskInput,
} from './api'
import { boardQueryKey } from './boardCache'
import { Select } from './Select'
import { TaskAttachments } from './TaskAttachments'
import { TaskRelations } from './TaskRelations'
import { TASK_PRIORITIES, TASK_STATUSES, TASK_TYPES } from './taskFields'


interface TaskDialogProps {
  mode: 'create' | 'edit'
  taskId?: string
  status?: Status
  parent?: string
  root?: string
  tasks: Task[]
  onClose: () => void
  onSaved: (task: Task) => void
  onOpenTask?: (id: string) => void
  onCreateSubtask?: (parentId: string) => void
  onDeleted?: () => void
}

export function TaskDialog({
  mode,
  taskId,
  status,
  parent,
  root,
  tasks,
  onClose,
  onSaved,
  onOpenTask,
  onCreateSubtask,
  onDeleted,
}: TaskDialogProps) {
  const [dirty, setDirty] = useState(false)

  const requestClose = useCallback(() => {
    if (!dirty || window.confirm('Discard unsaved changes?')) {
      onClose()
    }
  }, [dirty, onClose])

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        requestClose()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [requestClose])

  return (
    <div
      className="overlay"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) {
          requestClose()
        }
      }}
    >
      <div className="dialog" role="dialog" aria-modal="true" aria-label={mode === 'create' ? 'Create task' : 'Edit task'}>
        {mode === 'edit' && taskId ? (
          <EditTaskBody
            taskId={taskId}
            tasks={tasks}
            root={root}
            onClose={onClose}
            requestClose={requestClose}
            onDirtyChange={setDirty}
            onSaved={onSaved}
            onOpenTask={onOpenTask}
            onCreateSubtask={onCreateSubtask}
            onDeleted={onDeleted}
          />
        ) : (
          <TaskForm
            mode="create"
            status={status ?? 'todo'}
            parent={parent}
            tasks={tasks}
            onClose={requestClose}
            onDirtyChange={setDirty}
            onSaved={onSaved}
          />
        )}
      </div>
    </div>
  )
}

interface EditTaskBodyProps {
  taskId: string
  tasks: Task[]
  root?: string
  onClose: () => void
  requestClose: () => void
  onDirtyChange: (dirty: boolean) => void
  onSaved: (task: Task) => void
  onOpenTask?: (id: string) => void
  onCreateSubtask?: (parentId: string) => void
  onDeleted?: () => void
}

function EditTaskBody({
  taskId,
  tasks,
  root,
  onClose,
  requestClose,
  onDirtyChange,
  onSaved,
  onOpenTask,
  onCreateSubtask,
  onDeleted,
}: EditTaskBodyProps) {
  const query = useQuery({
    queryKey: ['task', taskId],
    queryFn: () => fetchTask(taskId),
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })

  const data = query.data
  if (!data) {
    if (query.isError) {
      return (
        <div className="dialog-error">
          <p>
            Could not load {taskId}: {query.error?.message ?? 'unknown error'}
          </p>
          <button type="button" onClick={onClose}>
            Close
          </button>
        </div>
      )
    }
    return <p className="state">Loading…</p>
  }

  return (
    <TaskForm
      key={taskId}
      mode="edit"
      initial={data}
      tasks={tasks}
      root={root}
      onClose={requestClose}
      onDirtyChange={onDirtyChange}
      onSaved={onSaved}
      onOpenTask={onOpenTask}
      onCreateSubtask={onCreateSubtask}
      onDeleted={onDeleted}
    />
  )
}

interface FormState {
  title: string
  type: string
  priority: string
  labels: string
  body: string
  status: Status
  parent: string
  blockedBy: string[]
}

interface AttachmentTarget {
  /** Stores files and returns the names they were saved under. */
  upload: (files: File[]) => Promise<string[]>
  remove: (name: string) => Promise<void>
  urlFor: (name: string) => string
  /** Upload token for the create request; empty while editing a task. */
  stage: string | undefined
}

interface TaskFormProps {
  mode: 'create' | 'edit'
  initial?: Task
  status?: Status
  parent?: string
  root?: string
  tasks: Task[]
  onClose: () => void
  onDirtyChange: (dirty: boolean) => void
  onSaved: (task: Task) => void
  onOpenTask?: (id: string) => void
  onCreateSubtask?: (parentId: string) => void
  onDeleted?: () => void
}

function initialState(mode: 'create' | 'edit', initial: Task | undefined, status: Status | undefined, parent: string | undefined): FormState {
  if (mode === 'edit' && initial) {
    return {
      title: initial.title,
      type: initial.type,
      priority: initial.priority,
      labels: initial.labels.join(', '),
      body: initial.body ?? '',
      status: initial.status,
      parent: initial.parent ?? '',
      blockedBy: initial.blockedBy,
    }
  }
  return {
    title: '',
    type: 'task',
    priority: 'medium',
    labels: '',
    body: '',
    status: status ?? 'todo',
    parent: parent ?? '',
    blockedBy: [],
  }
}

function sameForm(a: FormState, b: FormState): boolean {
  return (
    a.title === b.title &&
    a.type === b.type &&
    a.priority === b.priority &&
    a.labels === b.labels &&
    a.body === b.body &&
    a.status === b.status &&
    a.parent === b.parent &&
    a.blockedBy.join(',') === b.blockedBy.join(',')
  )
}

function parseLabels(value: string): string[] {
  return value
    .split(',')
    .map((label) => label.trim())
    .filter((label) => label.length > 0)
}

function toCreateInput(form: FormState, stage?: string): CreateTaskInput {
  return {
    title: form.title.trim(),
    type: form.type,
    priority: form.priority,
    labels: parseLabels(form.labels),
    body: form.body,
    status: form.status,
    parent: form.parent || undefined,
    blockedBy: form.blockedBy,
    stage,
  }
}

function toUpdateInput(form: FormState): UpdateTaskInput {
  return {
    title: form.title.trim(),
    type: form.type,
    priority: form.priority,
    labels: parseLabels(form.labels),
    body: form.body,
    parent: form.parent,
    blockedBy: form.blockedBy,
  }
}

function TaskForm({
  mode,
  initial,
  status,
  parent,
  root,
  tasks,
  onClose,
  onDirtyChange,
  onSaved,
  onOpenTask,
  onCreateSubtask,
  onDeleted,
}: TaskFormProps) {
  const [baseline, setBaseline] = useState<FormState>(() => initialState(mode, initial, status, parent))
  const [form, setForm] = useState<FormState>(baseline)
  const [version, setVersion] = useState(initial?.version ?? '')
  const [conflict, setConflict] = useState<Task | null>(null)
  const [deleteError, setDeleteError] = useState<string | null>(null)
  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'failed'>('idle')
  const [bodyMode, setBodyMode] = useState<'edit' | 'preview'>('edit')
  const queryClient = useQueryClient()
  const taskID = initial?.id
  const [attachments, setAttachments] = useState<Attachment[]>(initial?.attachments ?? [])
  // Uploads wait in a staging folder while the task does not exist yet.
  const [uploadToken] = useState(newUploadToken)
  const [uploading, setUploading] = useState(false)
  const [uploadError, setUploadError] = useState<string | null>(null)
  const textareaRef = useRef<HTMLTextAreaElement>(null)
  const attachmentTarget: AttachmentTarget = taskID
    ? {
        upload: (files) => uploadAttachments(taskID, files),
        remove: (name) => deleteAttachment(taskID, name),
        urlFor: (name) => attachmentURL(taskID, name),
        stage: undefined,
      }
    : {
        upload: (files) => stageAttachments(uploadToken, files),
        remove: (name) => deleteStagedAttachment(uploadToken, name),
        urlFor: (name) => stagedAttachmentURL(uploadToken, name),
        stage: uploadToken,
      }

  const dirty = !sameForm(form, baseline)
  useEffect(() => {
    onDirtyChange(dirty)
  }, [dirty, onDirtyChange])

  const create = useMutation({ mutationFn: createTask, onSuccess: onSaved })
  const update = useMutation({
    mutationFn: (input: { id: string; version: string; values: UpdateTaskInput }) =>
      updateTask(input.id, input.version, input.values),
    onSuccess: onSaved,
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409 && error.task) {
        setConflict(error.task)
      }
    },
  })
  const remove = useMutation({
    mutationFn: deleteTask,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: boardQueryKey })
      onDeleted?.()
    },
    onError: (error) => setDeleteError(error.message),
  })

  const pending = create.isPending || update.isPending || remove.isPending
  const invalidDocument = initial?.warnings?.some((warning) => warning.includes('invalid frontmatter')) ?? false
  const canSave = !pending && !invalidDocument && form.title.trim() !== ''

  const typeOptions: readonly string[] = (TASK_TYPES as readonly string[]).includes(form.type)
    ? TASK_TYPES
    : [...TASK_TYPES, form.type]
  const priorityOptions: readonly string[] = (TASK_PRIORITIES as readonly string[]).includes(form.priority)
    ? TASK_PRIORITIES
    : [...TASK_PRIORITIES, form.priority]

  const submit = () => {
    if (!canSave) {
      return
    }
    if (mode === 'create') {
      create.mutate(toCreateInput(form, attachments.length > 0 ? attachmentTarget.stage : undefined))
      return
    }
    if (!initial) {
      return
    }
    setConflict(null)
    update.mutate({ id: initial.id, version, values: toUpdateInput(form) })
  }

  const submitRef = useRef(submit)
  useEffect(() => {
    submitRef.current = submit
  })

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
        event.preventDefault()
        submitRef.current()
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [])

  const loadLatest = () => {
    if (!conflict) {
      return
    }
    const next = initialState('edit', conflict, undefined, undefined)
    setForm(next)
    setBaseline(next)
    setVersion(conflict.version)
    setConflict(null)
    update.reset()
  }

  const overwrite = () => {
    if (!conflict || !initial) {
      return
    }
    setVersion(conflict.version)
    setConflict(null)
    update.mutate({ id: initial.id, version: conflict.version, values: toUpdateInput(form) })
  }

  const openRelated = (id: string) => {
    if (!onOpenTask || id === initial?.id) {
      return
    }
    if (dirty && !window.confirm('Discard unsaved changes?')) {
      return
    }
    onOpenTask(id)
  }

  const folderPath = initial && root ? `${root}/${initial.status}/${initial.id}` : null

  const copyFolder = async () => {
    if (!folderPath) {
      return
    }
    try {
      await navigator.clipboard.writeText(folderPath)
      setCopyState('copied')
    } catch {
      setCopyState('failed')
    }
  }

  const requestDelete = async () => {
    if (!initial || !onDeleted) {
      return
    }
    setDeleteError(null)
    try {
      const impact = await fetchDeleteImpact(initial.id)
      const references = impact.references.map((reference) => `${reference.id} (${reference.field})`)
      const message =
        references.length === 0
          ? `Delete ${initial.id}?`
          : `Delete ${initial.id}? These tasks reference it:\n${references.join('\n')}`
      if (!window.confirm(message)) {
        return
      }
      remove.mutate(initial.id)
    } catch (error) {
      setDeleteError(error instanceof Error ? error.message : String(error))
    }
  }

  const uploadFiles = async (files: File[], insert: 'cursor' | 'append' | 'none') => {
    if (files.length === 0) {
      return
    }
    setUploading(true)
    setUploadError(null)
    const cursor = insert === 'cursor' ? (textareaRef.current?.selectionStart ?? null) : null
    try {
      const names = await attachmentTarget.upload(files)
      const uploaded: Attachment[] = names.map((name, index) => {
        const file = files[index]
        return {
          name,
          size: file?.size ?? 0,
          mime: file?.type || 'application/octet-stream',
          isImage: file ? file.type.startsWith('image/') : false,
          modTime: new Date().toISOString(),
        }
      })
      setAttachments((current) => [...current, ...uploaded])

      const links = uploaded
        .filter((attachment) => attachment.isImage)
        .map((attachment) => `![](${attachment.name})`)
      if (links.length > 0 && insert !== 'none') {
        const insertion = links.join('\n')
        if (insert === 'cursor' && cursor !== null) {
          setForm((current) => {
            const position = Math.min(cursor, current.body.length)
            return { ...current, body: current.body.slice(0, position) + insertion + current.body.slice(position) }
          })
          requestAnimationFrame(() => {
            const textarea = textareaRef.current
            if (textarea) {
              const position = Math.min(cursor + insertion.length, textarea.value.length)
              textarea.setSelectionRange(position, position)
              textarea.focus()
            }
          })
        } else {
          setForm((current) => {
            const separator = current.body === '' || current.body.endsWith('\n') ? '' : '\n'
            return { ...current, body: `${current.body}${separator}${insertion}` }
          })
        }
      }

      void queryClient.invalidateQueries({ queryKey: ['board'] })
      if (taskID) {
        void queryClient.invalidateQueries({ queryKey: ['task', taskID] })
      }
    } catch (error) {
      setUploadError(error instanceof Error ? error.message : 'upload failed')
    } finally {
      setUploading(false)
    }
  }

  const removeAttachment = async (name: string) => {
    setUploadError(null)
    try {
      await attachmentTarget.remove(name)
    } catch (error) {
      // A file the agent already removed is gone either way: drop it locally.
      if (!(error instanceof ApiError) || error.status !== 404) {
        setUploadError(error instanceof Error ? error.message : 'delete failed')
        return
      }
    }
    setAttachments((current) => current.filter((attachment) => attachment.name !== name))
    void queryClient.invalidateQueries({ queryKey: ['board'] })
    if (taskID) {
      void queryClient.invalidateQueries({ queryKey: ['task', taskID] })
    }
  }

  const handleDrop = (event: DragEvent<HTMLFormElement>) => {
    event.preventDefault()
    const files = Array.from(event.dataTransfer.files)
    if (files.length > 0) {
      void uploadFiles(files, 'append')
    }
  }

  const handlePaste = (event: ClipboardEvent<HTMLTextAreaElement>) => {
    const files = Array.from(event.clipboardData.files)
    if (!files.some((file) => file.type.startsWith('image/'))) {
      return
    }
    event.preventDefault()
    const unnamed = files.map((file) => new File([file], '', { type: file.type }))
    void uploadFiles(unnamed, 'cursor')
  }

  const error = create.error ?? update.error

  const markdownComponents: Components = {
    a: ({ href, children }) => (
      <a href={href} target="_blank" rel="noreferrer">
        {children}
      </a>
    ),
    img: ({ src, alt }) => <AttachmentImage src={src} alt={alt} urlFor={attachmentTarget.urlFor} />,
  }

  return (
    <form
      className="task-form"
      onDragOver={(event) => event.preventDefault()}
      onDrop={handleDrop}
      onSubmit={(event) => {
        event.preventDefault()
        submit()
      }}
    >
      <header className="dialog-header">
        <h2>{mode === 'create' ? 'New task' : initial?.id}</h2>
        <button type="button" className="icon-button" onClick={onClose} aria-label="Close">
          ×
        </button>
      </header>

      {conflict ? (
        <div className="conflict">
          <p>This task changed on disk.</p>
          <div className="conflict-actions">
            <button type="button" onClick={loadLatest}>
              Load new version
            </button>
            <button type="button" onClick={overwrite}>
              Overwrite mine
            </button>
          </div>
        </div>
      ) : null}

      <label className="field">
        <span>Title</span>
        <input value={form.title} autoFocus onChange={(event) => setForm({ ...form, title: event.target.value })} />
      </label>

      <div className="field-row">
        <div className="field">
          <span>Type</span>
          <Select
            value={form.type}
            options={typeOptions.map((type) => ({ value: type, label: type }))}
            ariaLabel="Type"
            onChange={(type) => setForm({ ...form, type })}
          />
        </div>

        <div className="field">
          <span>Priority</span>
          <Select
            value={form.priority}
            options={priorityOptions.map((priority) => ({ value: priority, label: priority }))}
            ariaLabel="Priority"
            onChange={(priority) => setForm({ ...form, priority })}
          />
        </div>

        {mode === 'create' ? (
          <div className="field">
            <span>Column</span>
            <Select
              value={form.status}
              options={TASK_STATUSES.map((status) => ({ value: status, label: status }))}
              ariaLabel="Column"
              onChange={(status) => setForm({ ...form, status: status as Status })}
            />
          </div>
        ) : null}
      </div>

      <label className="field">
        <span>Labels</span>
        <input
          value={form.labels}
          placeholder="physics, level-2"
          onChange={(event) => setForm({ ...form, labels: event.target.value })}
        />
      </label>

      <div className="field field-grow">
        <div className="field-heading">
          <span>Description</span>
          <div className="segmented" role="group" aria-label="Description mode">
            <button
              type="button"
              className={bodyMode === 'edit' ? 'active' : undefined}
              aria-pressed={bodyMode === 'edit'}
              onClick={() => setBodyMode('edit')}
            >
              Edit
            </button>
            <button
              type="button"
              className={bodyMode === 'preview' ? 'active' : undefined}
              aria-pressed={bodyMode === 'preview'}
              onClick={() => setBodyMode('preview')}
            >
              Preview
            </button>
          </div>
        </div>

        {bodyMode === 'edit' ? (
          <textarea
            ref={textareaRef}
            aria-label="Description"
            value={form.body}
            rows={12}
            onChange={(event) => setForm({ ...form, body: event.target.value })}
            onPaste={handlePaste}
          />
        ) : (
          <div className="markdown-preview">
            {form.body.trim() === '' ? (
              <p className="empty">Nothing to preview yet.</p>
            ) : (
              <ReactMarkdown remarkPlugins={[remarkGfm]} components={markdownComponents}>
                {form.body}
              </ReactMarkdown>
            )}
          </div>
        )}
      </div>

      <TaskAttachments
        urlFor={attachmentTarget.urlFor}
        attachments={attachments}
        uploading={uploading}
        error={uploadError}
        onUpload={(files) => void uploadFiles(files, 'none')}
        onRemove={(name) => void removeAttachment(name)}
      />

      <TaskRelations
        tasks={tasks}
        task={initial}
        parent={form.parent}
        blockedBy={form.blockedBy}
        onParentChange={(id) => setForm({ ...form, parent: id })}
        onBlockedByChange={(ids) => setForm({ ...form, blockedBy: ids })}
        onOpenTask={onOpenTask ? openRelated : undefined}
        onCreateSubtask={onCreateSubtask}
      />

      {folderPath ? (
        <div className="task-path">
          <span>Folder</span>
          <code>{folderPath}</code>
          <button type="button" onClick={() => void copyFolder()}>
            {copyState === 'copied' ? 'Copied' : 'Copy path'}
          </button>
          {copyState === 'failed' ? <span className="form-error">Copy failed</span> : null}
        </div>
      ) : null}

      {invalidDocument ? (
        <p className="form-error">Frontmatter on disk is invalid. Fix desc.md before saving.</p>
      ) : null}
      {error && !conflict ? <p className="form-error">{error.message}</p> : null}
      {deleteError ? <p className="form-error">{deleteError}</p> : null}

      <footer className="dialog-actions">
        {mode === 'edit' && onDeleted ? (
          <button type="button" className="danger" onClick={() => void requestDelete()} disabled={pending}>
            Delete
          </button>
        ) : null}
        <div className="dialog-actions-main">
          <button type="button" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className="primary" disabled={!canSave}>
            {pending ? 'Saving…' : 'Save'}
          </button>
        </div>
      </footer>
    </form>
  )
}

function AttachmentImage({ src, alt, urlFor }: { src?: string; alt?: string; urlFor: (name: string) => string }) {
  if (!src) {
    return alt ? <span>{alt}</span> : null
  }
  if (/^[a-z][a-z0-9+.-]*:/i.test(src)) {
    return <img src={src} alt={alt ?? ''} loading="lazy" />
  }
  const name = src.replace(/^\.\//, '')
  if (name.includes('/') || name.includes('..')) {
    return alt ? <span>{alt}</span> : null
  }
  return <img src={urlFor(name)} alt={alt ?? name} loading="lazy" />
}

function newUploadToken(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('')
}
