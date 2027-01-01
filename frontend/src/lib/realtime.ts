import { apiRequest } from './api'
import type { RecordItem } from './records'

export type RealtimeStatus = 'connecting' | 'live' | 'reconnecting' | 'error' | 'stopped'
export type LiveStatus = RealtimeStatus | 'off'

export function realtimeStatusLabel(paused: boolean, status: LiveStatus): string {
  if (paused) {
    return 'Paused'
  }
  switch (status) {
    case 'live':
      return 'Live'
    case 'connecting':
      return 'Connecting'
    case 'reconnecting':
      return 'Reconnecting'
    case 'error':
      return 'Unavailable'
    default:
      return 'Off'
  }
}

export interface RealtimeChange {
  action: string
  record: RecordItem
}

export interface RealtimeOptions {
  topic: string
  onEvent: (change: RealtimeChange) => void
  onStatus?: (status: RealtimeStatus) => void
}

export interface RealtimeConnection {
  close: () => void
}

interface RealtimePayload {
  action?: unknown
  record?: unknown
}

function parseConnectId(data: unknown): string {
  if (typeof data !== 'string') {
    return ''
  }
  try {
    const parsed = JSON.parse(data) as { clientId?: unknown }
    return typeof parsed.clientId === 'string' ? parsed.clientId : ''
  } catch {
    return ''
  }
}

function parseChange(data: unknown): RealtimeChange | null {
  if (typeof data !== 'string') {
    return null
  }
  try {
    const parsed = JSON.parse(data) as RealtimePayload
    if (typeof parsed.action !== 'string' || !parsed.record || typeof parsed.record !== 'object') {
      return null
    }
    const record = parsed.record as RecordItem
    if (typeof record.id !== 'string' || record.id === '') {
      return null
    }
    return { action: parsed.action, record }
  } catch {
    return null
  }
}

export function connectRealtime(options: RealtimeOptions): RealtimeConnection {
  const source = new EventSource('/api/realtime')
  let closed = false

  const setStatus = (status: RealtimeStatus): void => {
    if (!closed) {
      options.onStatus?.(status)
    }
  }

  setStatus('connecting')

  // Each reconnect sends a new PB_CONNECT. Only the latest subscription POST may change the
  // status or close the stream; a late result from a superseded client is ignored.
  let generation = 0

  source.addEventListener('PB_CONNECT', (event) => {
    if (closed) {
      return
    }
    generation += 1
    const current = generation
    const clientId = parseConnectId((event as MessageEvent).data)
    if (clientId === '') {
      setStatus('error')
      return
    }
    apiRequest<null>('/realtime', {
      method: 'POST',
      body: { clientId, subscriptions: [options.topic] },
    })
      .then(() => {
        if (current === generation) {
          setStatus('live')
        }
      })
      .catch(() => {
        if (current !== generation || closed) {
          return
        }
        setStatus('error')
        source.close()
      })
  })

  source.addEventListener(options.topic, (event) => {
    if (closed) {
      return
    }
    const change = parseChange((event as MessageEvent).data)
    if (change) {
      options.onEvent(change)
    }
  })

  source.addEventListener('open', () => {
    if (!closed) {
      setStatus('connecting')
    }
  })

  source.addEventListener('error', () => {
    if (!closed) {
      setStatus('reconnecting')
    }
  })

  return {
    close: () => {
      if (closed) {
        return
      }
      closed = true
      source.close()
      options.onStatus?.('stopped')
    },
  }
}
