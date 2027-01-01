import type { LogEntry } from './logs'

const DETAIL_SKIP = new Set(['id', 'level', 'message', 'created'])

export function formatLogTime(value: string): string {
  const parsed = new Date(value)
  if (Number.isNaN(parsed.getTime())) {
    return value
  }
  return parsed.toLocaleString()
}

export function logLevelClass(level: string): string {
  switch (level) {
    case 'error':
      return 'level-error'
    case 'warn':
      return 'level-warn'
    case 'debug':
      return 'level-debug'
    default:
      return 'level-info'
  }
}

export function logSummary(entry: LogEntry): string {
  if (typeof entry.message === 'string' && entry.message !== '') {
    return entry.message
  }
  return '(no message)'
}

export function logDetailEntries(entry: LogEntry): Array<[string, string]> {
  const rows: Array<[string, string]> = []
  for (const [key, value] of Object.entries(entry)) {
    if (DETAIL_SKIP.has(key)) {
      continue
    }
    const text = typeof value === 'string' ? value : JSON.stringify(value)
    rows.push([key, text ?? ''])
  }
  return rows
}
