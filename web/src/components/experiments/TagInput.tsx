import { Plus, Tag, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import type { ExperimentTagCount } from '../../lib/api'

export const MAX_EXPERIMENT_TAGS = 20
export const MAX_EXPERIMENT_TAG_LEN = 32

export function normalizeTagInput(raw: string): string {
  return raw.trim().toLowerCase()
}

export function validateTag(tag: string): string | null {
  if (!tag) return null
  if (tag.length > MAX_EXPERIMENT_TAG_LEN) {
    return `Tag cannot exceed ${MAX_EXPERIMENT_TAG_LEN} characters.`
  }
  if (/[\s,]/.test(tag)) {
    return 'Tags cannot contain spaces or commas.'
  }
  return null
}

/**
 * Merges a raw comma-separated draft string into an existing tag list,
 * validating each tag and enforcing maxTags.
 */
export function mergeDraftTags(
  tags: string[],
  rawValue: string,
  maxTags = MAX_EXPERIMENT_TAGS,
): { tags: string[]; error: string | null } {
  const parts = rawValue.split(',').map(normalizeTagInput).filter(Boolean)
  if (parts.length === 0) {
    return { tags, error: null }
  }
  const next = [...tags]
  for (const part of parts) {
    const err = validateTag(part)
    if (err) {
      return { tags, error: err }
    }
    if (next.includes(part)) continue
    if (next.length >= maxTags) {
      return { tags, error: `Maximum ${maxTags} tags allowed.` }
    }
    next.push(part)
  }
  next.sort()
  return { tags: next, error: null }
}

interface TagInputProps {
  tags: string[]
  onChange: (next: string[]) => void
  suggestions?: ExperimentTagCount[]
  placeholder?: string
  maxTags?: number
  /** Optional controlled draft value so parent forms can enable submit or merge uncommitted text. */
  draft?: string
  onDraftChange?: (draft: string) => void
}

export function TagInput({
  tags,
  onChange,
  suggestions = [],
  placeholder = 'Add tag (Enter or comma)...',
  maxTags = MAX_EXPERIMENT_TAGS,
  draft: controlledDraft,
  onDraftChange,
}: TagInputProps) {
  const [internalDraft, setInternalDraft] = useState('')
  const [error, setError] = useState<string | null>(null)

  const isControlledDraft = controlledDraft !== undefined
  const draft = isControlledDraft ? controlledDraft : internalDraft
  const setDraft = (next: string) => {
    if (!isControlledDraft) setInternalDraft(next)
    onDraftChange?.(next)
  }

  const addRawTags = (rawValue: string) => {
    const result = mergeDraftTags(tags, rawValue, maxTags)
    if (result.error) {
      setError(result.error)
      return
    }
    if (result.tags !== tags) {
      onChange(result.tags)
    }
    setDraft('')
    setError(null)
  }

  const removeTag = (tag: string) => {
    onChange(tags.filter((t) => t !== tag))
    setError(null)
  }

  const filteredSuggestions = useMemo(() => {
    const q = normalizeTagInput(draft)
    return suggestions
      .filter((s) => !tags.includes(s.tag) && (!q || s.tag.includes(q)))
      .slice(0, 10)
  }, [suggestions, tags, draft])

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      // Always prevent Enter from accidentally submitting an enclosing <form>,
      // even when draft is empty.
      e.preventDefault()
      if (draft.trim()) {
        addRawTags(draft)
      }
    } else if (e.key === ',') {
      e.preventDefault()
      if (draft.trim()) {
        addRawTags(draft)
      }
    } else if (e.key === 'Backspace' && draft === '' && tags.length > 0) {
      onChange(tags.slice(0, -1))
      setError(null)
    }
  }

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-1.5 min-h-[38px] px-2.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) focus-within:border-(--e-ink) transition-colors">
        {tags.map((tag) => (
          <span
            key={tag}
            className="inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs font-mono-num text-(--e-ink)"
          >
            <span>{tag}</span>
            <button
              type="button"
              onClick={() => removeTag(tag)}
              aria-label={`Remove tag ${tag}`}
              className="text-(--e-muted) hover:text-(--e-ink) transition-colors"
            >
              <X className="w-3 h-3" />
            </button>
          </span>
        ))}
        <input
          type="text"
          value={draft}
          onChange={(e) => {
            setDraft(e.target.value)
            if (error) setError(null)
          }}
          onKeyDown={handleKeyDown}
          onBlur={() => {
            if (draft.trim()) {
              addRawTags(draft)
            }
          }}
          placeholder={tags.length === 0 ? placeholder : 'Add another...'}
          className="flex-1 min-w-[140px] bg-transparent text-sm text-(--e-ink) placeholder:text-(--e-muted) focus:outline-none py-0.5"
        />
        {draft.trim() && (
          <button
            type="button"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => addRawTags(draft)}
            className="inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-xs text-(--e-ink) transition-colors"
          >
            <Plus className="w-3 h-3" />
            <span>Add</span>
          </button>
        )}
      </div>

      {error && <div className="text-xs text-(--e-loss)">{error}</div>}

      {filteredSuggestions.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="inline-flex items-center gap-1 text-xs text-(--e-muted)">
            <Tag className="w-3 h-3" />
            <span>Existing:</span>
          </span>
          {filteredSuggestions.map((item) => (
            <button
              key={item.tag}
              type="button"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => addRawTags(item.tag)}
              className="inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-xs font-mono-num text-(--e-secondary) hover:text-(--e-ink) transition-colors"
            >
              <span>{item.tag}</span>
              <span className="text-(--e-muted)">{item.count}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
