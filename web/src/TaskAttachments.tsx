import { useRef, useState } from 'react'
import { attachmentURL } from './api'
import type { Attachment } from './types'

interface TaskAttachmentsProps {
  taskID: string
  attachments: Attachment[]
  uploading: boolean
  error: string | null
  onUpload: (files: File[]) => void
  onRemove: (name: string) => void
}

export function TaskAttachments({ taskID, attachments, uploading, error, onUpload, onRemove }: TaskAttachmentsProps) {
  const [preview, setPreview] = useState<Attachment | null>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)

  return (
    <>
      <section className="attachments">
        <div className="field-heading">
          <span>Attachments</span>
          <div className="attachment-actions">
            <button type="button" onClick={() => fileInputRef.current?.click()} disabled={uploading}>
              Attach files
            </button>
            <input
              ref={fileInputRef}
              type="file"
              multiple
              hidden
              onChange={(event) => {
                const files = Array.from(event.target.files ?? [])
                event.target.value = ''
                if (files.length > 0) {
                  onUpload(files)
                }
              }}
            />
          </div>
        </div>

        {uploading ? <p className="empty">Uploading…</p> : null}
        {error ? <p className="form-error">{error}</p> : null}

        {attachments.length === 0 ? (
          <p className="empty">No attachments. Drop files here or paste a screenshot.</p>
        ) : (
          <ul className="attachment-list">
            {attachments.map((attachment) => (
              <li key={attachment.name} className="attachment">
                {attachment.isImage ? (
                  <button
                    type="button"
                    className="attachment-preview"
                    aria-label={`Preview ${attachment.name}`}
                    onClick={() => setPreview(attachment)}
                  >
                    <img src={attachmentURL(taskID, attachment.name)} alt={attachment.name} loading="lazy" />
                  </button>
                ) : null}
                <div className="attachment-meta">
                  <span className="attachment-name">{attachment.name}</span>
                  <span className="attachment-size">{formatBytes(attachment.size)}</span>
                </div>
                <div className="attachment-actions">
                  <a href={attachmentURL(taskID, attachment.name)} download={attachment.name}>
                    Download
                  </a>
                  <button type="button" onClick={() => onRemove(attachment.name)} disabled={uploading}>
                    Delete
                  </button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </section>

      {preview ? (
        <div className="overlay lightbox" role="presentation" onClick={() => setPreview(null)}>
          <img src={attachmentURL(taskID, preview.name)} alt={preview.name} />
          <button
            type="button"
            className="icon-button lightbox-close"
            aria-label="Close preview"
            onClick={() => setPreview(null)}
          >
            ×
          </button>
        </div>
      ) : null}
    </>
  )
}

function formatBytes(size: number): string {
  if (size < 1024) {
    return `${size} B`
  }
  if (size < 1024 * 1024) {
    return `${(size / 1024).toFixed(1)} KB`
  }
  return `${(size / (1024 * 1024)).toFixed(1)} MB`
}
