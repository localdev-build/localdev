import { useState, type KeyboardEvent } from "react"

import { Icon } from "@/components/icon"

interface EnvVariablesEditorProps {
  variables: Map<string, string>
  onChange?: (variables: Map<string, string>) => void
  readOnly?: boolean
  title?: string
  className?: string
}

export function EnvVariablesEditor({
  variables,
  onChange,
  readOnly = false,
  title = "Environment variables",
  className,
}: EnvVariablesEditorProps) {
  const [editingKey, setEditingKey] = useState<string | null>(null)
  const [editValue, setEditValue] = useState("")
  const [isAddingNew, setIsAddingNew] = useState(false)
  const [newKey, setNewKey] = useState("")
  const [newValue, setNewValue] = useState("")

  const editable = !readOnly && !!onChange
  const trimmedNewKey = newKey.trim()
  const duplicateKey = trimmedNewKey !== "" && variables.has(trimmedNewKey)

  const handleEdit = (key: string, currentValue: string) => {
    setEditingKey(key)
    setEditValue(currentValue)
  }

  const handleSaveEdit = (key: string) => {
    if (onChange) {
      const newVariables = new Map(variables)
      newVariables.set(key, editValue)
      onChange(newVariables)
    }
    setEditingKey(null)
    setEditValue("")
  }

  const handleCancelEdit = () => {
    setEditingKey(null)
    setEditValue("")
  }

  const handleDelete = (key: string) => {
    if (onChange) {
      const newVariables = new Map(variables)
      newVariables.delete(key)
      onChange(newVariables)
    }
  }

  const handleAddNew = () => {
    if (!trimmedNewKey || duplicateKey || !onChange) return
    const newVariables = new Map(variables)
    newVariables.set(trimmedNewKey, newValue)
    onChange(newVariables)
    setNewKey("")
    setNewValue("")
    setIsAddingNew(false)
  }

  const handleCancelAdd = () => {
    setNewKey("")
    setNewValue("")
    setIsAddingNew(false)
  }

  const onKeys = (save: () => void, cancel: () => void) => (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter") {
      event.preventDefault()
      save()
    } else if (event.key === "Escape") {
      event.preventDefault()
      event.stopPropagation()
      cancel()
    }
  }

  const entries = Array.from(variables.entries())

  return (
    <div className={`env-editor${className ? ` ${className}` : ""}`}>
      <div className="env-head">
        <span>
          {title}
          {entries.length > 0 && ` (${entries.length})`}
        </span>
        {editable && !isAddingNew && (
          <button onClick={() => setIsAddingNew(true)}>
            <Icon name="plus" size={14} /> Add variable
          </button>
        )}
      </div>

      {entries.length === 0 && !isAddingNew && (
        <p className="env-empty">No environment variables configured.</p>
      )}

      {entries.map(([key, value]) =>
        editingKey === key ? (
          <div className="env-row" key={key}>
            <code>{key}</code>
            <input
              aria-label={`Value of ${key}`}
              value={editValue}
              onChange={(e) => setEditValue(e.target.value)}
              onKeyDown={onKeys(() => handleSaveEdit(key), handleCancelEdit)}
              autoFocus
            />
            <span className="env-actions">
              <button onClick={() => handleSaveEdit(key)} aria-label={`Save ${key}`} title="Save">
                <Icon name="check" size={15} />
              </button>
              <button onClick={handleCancelEdit} aria-label="Cancel editing" title="Cancel">
                <Icon name="close" size={15} />
              </button>
            </span>
          </div>
        ) : (
          <div className="env-row" key={key}>
            <code>{key}</code>
            <span>{value}</span>
            {editable ? (
              <span className="env-actions">
                <button onClick={() => handleEdit(key, value)} aria-label={`Edit ${key}`} title="Edit">
                  <Icon name="edit" size={14} />
                </button>
                <button
                  className="danger"
                  onClick={() => handleDelete(key)}
                  aria-label={`Delete ${key}`}
                  title="Delete"
                >
                  <Icon name="close" size={15} />
                </button>
              </span>
            ) : (
              <span />
            )}
          </div>
        ),
      )}

      {isAddingNew && (
        <>
          <div className="env-row">
            <input
              aria-label="Variable name"
              placeholder="VARIABLE_NAME"
              value={newKey}
              onChange={(e) => setNewKey(e.target.value)}
              onKeyDown={onKeys(handleAddNew, handleCancelAdd)}
              autoFocus
            />
            <input
              aria-label="Variable value"
              placeholder="value"
              value={newValue}
              onChange={(e) => setNewValue(e.target.value)}
              onKeyDown={onKeys(handleAddNew, handleCancelAdd)}
            />
            <span className="env-actions">
              <button
                onClick={handleAddNew}
                disabled={!trimmedNewKey || duplicateKey}
                aria-label="Add variable"
                title="Add"
              >
                <Icon name="check" size={15} />
              </button>
              <button onClick={handleCancelAdd} aria-label="Cancel adding variable" title="Cancel">
                <Icon name="close" size={15} />
              </button>
            </span>
          </div>
          {duplicateKey && (
            <p className="env-error">A variable named {trimmedNewKey} already exists.</p>
          )}
        </>
      )}
    </div>
  )
}
