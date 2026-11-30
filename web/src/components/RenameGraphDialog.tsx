import { useEffect, useId, useRef, useState, type SubmitEvent } from 'react'

export function RenameGraphDialog({ title, onClose, onRename }: {
  title: string
  onClose: () => void
  onRename: (title: string) => Promise<void>
}) {
  const dialogRef = useRef<HTMLDialogElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const headingId = useId()
  const [name, setName] = useState(title)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const newTitle = name.trim()
  const canSave = !busy && newTitle !== '' && newTitle !== title

  useEffect(() => {
    const dialog = dialogRef.current
    if (!dialog) return
    dialog.showModal()
    inputRef.current?.select()
    return () => dialog.close()
  }, [])

  const save = async (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!canSave) return
    setBusy(true)
    setError(null)
    try {
      await onRename(newTitle)
      onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Не удалось переименовать граф.')
      setBusy(false)
    }
  }

  return (
    <dialog
      ref={dialogRef}
      className="modal rename-dialog"
      aria-labelledby={headingId}
      onCancel={(event) => {
        event.preventDefault()
        if (!busy) onClose()
      }}
    >
      <h2 id={headingId} className="modal-title">Переименовать граф</h2>
      <form onSubmit={save} className="rename-form">
        <label className="rename-field">
          Название графа
          <input ref={inputRef} value={name} onChange={(event) => setName(event.target.value)} readOnly={busy} />
        </label>
        {error && <p className="modal-error" role="alert">{error}</p>}
        <div className="modal-actions">
          <button type="button" className="button" disabled={busy} onClick={onClose}>Отмена</button>
          <button type="submit" className="button primary" disabled={!canSave}>
            {busy ? 'Сохраняем…' : 'Сохранить'}
          </button>
        </div>
      </form>
    </dialog>
  )
}
