// import * as React from "react"
import { useState } from "react"
import { Input } from "@/components/ui/input"
import { Button } from "@/components/ui/button"
import { Pencil, Check, X, Plus, Trash2 } from "lucide-react"
import { cn } from "@/lib/utils"

interface EnvVariablesEditorProps {
  variables: Map<string, string>
  onChange?: (variables: Map<string, string>) => void
  readOnly?: boolean
  className?: string
}

export function EnvVariablesEditor({
  variables,
  onChange,
  readOnly = false,
  className,
}: EnvVariablesEditorProps) {
  const [editingKey, setEditingKey] = useState<string | null>(null)
  const [editValue, setEditValue] = useState("")
  const [isAddingNew, setIsAddingNew] = useState(false)
  const [newKey, setNewKey] = useState("")
  const [newValue, setNewValue] = useState("")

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
    if (newKey.trim() && onChange) {
      const newVariables = new Map(variables)
      newVariables.set(newKey.trim(), newValue)
      onChange(newVariables)
      setNewKey("")
      setNewValue("")
      setIsAddingNew(false)
    }
  }

  const handleCancelAdd = () => {
    setNewKey("")
    setNewValue("")
    setIsAddingNew(false)
  }

  const entries = Array.from(variables.entries())

  return (
    <div className={cn("space-y-2", className)}>
      {entries.length === 0 && !isAddingNew ? (
        <p className="text-sm text-muted-foreground">No environment variables configured.</p>
      ) : (
        <div className="bg-muted/50 rounded-md divide-y divide-border/50">
          {entries.map(([key, value]) => (
            <div key={key} className="p-3">
              {editingKey === key ? (
                <div className="space-y-2">
                  <span className="text-xs font-semibold text-muted-foreground">{key}</span>
                  <div className="flex gap-2">
                    <Input
                      value={editValue}
                      onChange={(e) => setEditValue(e.target.value)}
                      className="flex-1 font-mono text-sm"
                      autoFocus
                    />
                    <Button size="sm" variant="ghost" onClick={() => handleSaveEdit(key)}>
                      <Check className="h-4 w-4 text-green-500" />
                    </Button>
                    <Button size="sm" variant="ghost" onClick={handleCancelEdit}>
                      <X className="h-4 w-4 text-red-500" />
                    </Button>
                  </div>
                </div>
              ) : (
                <div className="flex items-start justify-between gap-2">
                  <div className="flex flex-col gap-1 flex-1 min-w-0">
                    <span className="text-xs font-semibold text-muted-foreground">{key}</span>
                    <code className="font-mono text-sm break-all">{value}</code>
                  </div>
                  {!readOnly && (
                    <div className="flex gap-1 shrink-0">
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => handleEdit(key, value)}
                        className="h-7 w-7 p-0"
                      >
                        <Pencil className="h-3 w-3" />
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => handleDelete(key)}
                        className="h-7 w-7 p-0 text-destructive hover:text-destructive"
                      >
                        <Trash2 className="h-3 w-3" />
                      </Button>
                    </div>
                  )}
                </div>
              )}
            </div>
          ))}
        </div>
      )}

      {isAddingNew && (
        <div className="bg-muted/50 p-3 rounded-md space-y-2 border border-dashed border-border">
          <div className="grid grid-cols-2 gap-2">
            <Input
              placeholder="Variable name"
              value={newKey}
              onChange={(e) => setNewKey(e.target.value)}
              className="font-mono text-sm"
              autoFocus
            />
            <Input
              placeholder="Value"
              value={newValue}
              onChange={(e) => setNewValue(e.target.value)}
              className="font-mono text-sm"
            />
          </div>
          <div className="flex justify-end gap-2">
            <Button size="sm" variant="ghost" onClick={handleCancelAdd}>
              Cancel
            </Button>
            <Button size="sm" onClick={handleAddNew} disabled={!newKey.trim()}>
              Add
            </Button>
          </div>
        </div>
      )}

      {!readOnly && !isAddingNew && (
        <Button
          size="sm"
          variant="outline"
          onClick={() => setIsAddingNew(true)}
          className="gap-2"
        >
          <Plus className="h-4 w-4" />
          Add Variable
        </Button>
      )}
    </div>
  )
}
