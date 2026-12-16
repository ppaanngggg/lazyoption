import { Loader2 } from 'lucide-react'
import { useState } from 'react'
import type { ExperimentTagCount } from '../../lib/api'
import { BTN_PRIMARY_CLASS, BTN_SECONDARY_CLASS } from '../ui/formStyles'
import { Modal, ModalBody, ModalFooter } from '../ui/Modal'
import { mergeDraftTags, TagInput } from './TagInput'

interface BatchTagsModalProps {
  mode: 'add' | 'remove'
  selectedCount: number
  suggestions: ExperimentTagCount[]
  isPending: boolean
  error?: string | null
  onSubmit: (tags: string[]) => void
  onClose: () => void
}

export function BatchTagsModal({
  mode,
  selectedCount,
  suggestions,
  isPending,
  error = null,
  onSubmit,
  onClose,
}: BatchTagsModalProps) {
  const [tags, setTags] = useState<string[]>([])
  const [draft, setDraft] = useState('')
  const [validationError, setValidationError] = useState<string | null>(null)

  const isAdd = mode === 'add'
  const expNoun = selectedCount === 1 ? 'experiment' : 'experiments'
  const canSubmit = !isPending && (tags.length > 0 || draft.trim().length > 0)

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    if (!canSubmit) return
    const merged = mergeDraftTags(tags, draft)
    if (merged.error) {
      setValidationError(merged.error)
      return
    }
    if (merged.tags.length === 0) return
    setValidationError(null)
    if (draft.trim()) {
      setTags(merged.tags)
      setDraft('')
    }
    onSubmit(merged.tags)
  }

  return (
    <Modal
      title={isAdd ? 'Add Tags to Selected Experiments' : 'Remove Tags from Selected Experiments'}
      subtitle={
        isAdd
          ? `Applies to ${selectedCount} selected ${expNoun}. Existing tags on each experiment are kept.`
          : `Select one or more tags to remove across ${selectedCount} selected ${expNoun}.`
      }
      maxWidthClass="max-w-lg"
      preventClose={isPending}
      onClose={onClose}
    >
      <form onSubmit={handleSubmit} className="flex flex-col flex-1 min-h-0">
        <ModalBody className="space-y-4">
          {!isAdd && suggestions.length > 0 && (
            <div className="space-y-2">
              <div className="text-xs text-(--e-muted)">
                Tags present on selected experiments (click to mark for removal):
              </div>
              <div className="flex flex-wrap gap-1.5">
                {suggestions.map((item) => {
                  const marked = tags.includes(item.tag)
                  return (
                    <button
                      key={item.tag}
                      type="button"
                      onClick={() =>
                        setTags((prev) =>
                          prev.includes(item.tag)
                            ? prev.filter((t) => t !== item.tag)
                            : [...prev, item.tag].sort(),
                        )
                      }
                      className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) border text-xs font-mono-num transition-colors ${
                        marked
                          ? 'border-(--e-loss)/50 bg-(--e-loss-fill) text-(--e-loss) font-medium'
                          : 'border-(--e-hairline) bg-(--e-canvas) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong)'
                      }`}
                    >
                      <span>{item.tag}</span>
                      <span className="opacity-75">
                        {item.count}/{selectedCount}
                      </span>
                    </button>
                  )
                })}
              </div>
            </div>
          )}

          <TagInput
            tags={tags}
            onChange={setTags}
            draft={draft}
            onDraftChange={(next) => {
              setDraft(next)
              if (validationError) setValidationError(null)
            }}
            suggestions={isAdd ? suggestions : []}
            placeholder={
              isAdd ? 'Enter tags to add (Enter or comma)...' : 'Or type tags to remove...'
            }
          />

          {(validationError || error) && (
            <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-sm text-(--e-loss)">
              {validationError ?? error}
            </div>
          )}
        </ModalBody>

        <ModalFooter>
          <button
            type="button"
            disabled={isPending}
            onClick={onClose}
            className={BTN_SECONDARY_CLASS}
          >
            Cancel
          </button>
          <button type="submit" disabled={!canSubmit} className={BTN_PRIMARY_CLASS}>
            {isPending && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
            <span>{isAdd ? 'Add Tags' : 'Remove Tags'}</span>
          </button>
        </ModalFooter>
      </form>
    </Modal>
  )
}
