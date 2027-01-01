import { apiRequest } from './api'

export type LogLevel = 'debug' | 'info' | 'warn' | 'error'

export const LOG_LEVELS: LogLevel[] = ['debug', 'info', 'warn', 'error']

export interface LogEntry {
  [key: string]: unknown
  id: string
  level: string
  message?: string
  created: string
}

export interface LogPage {
  items: LogEntry[]
  nextCursor?: string
}

export interface LogQuery {
  level: string
  from: string
  to: string
  cursor: string
  limit: number
}

export function fetchLogs(query: LogQuery): Promise<LogPage> {
  return apiRequest<LogPage>('/logs', {
    query: {
      level: query.level === '' ? undefined : query.level,
      from: query.from === '' ? undefined : query.from,
      to: query.to === '' ? undefined : query.to,
      cursor: query.cursor === '' ? undefined : query.cursor,
      limit: query.limit,
    },
  })
}
