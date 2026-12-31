import type { DestructiveChanges } from './collection_form'

export interface DestructiveCopy {
  title: string
  message: string
  confirmLabel: string
}

function quotedList(names: string[]): string {
  const parts: string[] = []
  for (const name of names) {
    parts.push(`"${name}"`)
  }
  return parts.join(', ')
}

export function destructiveCopy(changes: DestructiveChanges | null): DestructiveCopy {
  if (!changes) {
    return { title: '', message: '', confirmLabel: 'Confirm' }
  }
  const parts: string[] = []
  if (changes.removed.length > 0) {
    const names = quotedList(changes.removed)
    parts.push(`Removing the field(s) ${names} deletes their stored data and files.`)
  }
  if (changes.typeChanged.length > 0) {
    const entries: string[] = []
    for (const change of changes.typeChanged) {
      entries.push(`"${change.name}" (${change.from} → ${change.to})`)
    }
    parts.push(`Changing the field type of ${entries.join(', ')} may discard existing stored values.`)
  }
  parts.push('This cannot be undone.')
  let confirmLabel = 'Save destructive changes'
  if (changes.removed.length > 0 && changes.typeChanged.length === 0) {
    confirmLabel = 'Remove fields and save'
  } else if (changes.removed.length === 0 && changes.typeChanged.length > 0) {
    confirmLabel = 'Change types and save'
  }
  return {
    title: 'Confirm destructive schema changes',
    message: parts.join(' '),
    confirmLabel,
  }
}
