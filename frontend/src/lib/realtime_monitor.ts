import { apiRequest } from './api'

export type MonitorStatus = 'idle' | 'connecting' | 'live' | 'reconnecting' | 'error'

export interface MonitorEvent {
  seq: number
  topic: string
  receivedAt: string
  action: string
  recordId: string
  raw: string
}

export interface MonitorOptions {
  topics: string[]
  onEvent: (event: Omit<MonitorEvent, 'seq'>) => void
  onStatus: (status: MonitorStatus, message?: string) => void
}

export interface MonitorConnection {
  close: () => void
}

function parseClientId(data: unknown): string {
  if (typeof data !== 'string') {
    return ''
  }
  try {
    const parsed: unknown = JSON.parse(data)
    if (parsed && typeof parsed === 'object' && 'clientId' in parsed) {
      return typeof parsed.clientId === 'string' ? parsed.clientId : ''
    }
    return ''
  } catch {
    return ''
  }
}

interface EventDetail {
  action: string
  recordId: string
}

interface EventPayload {
  action?: unknown
  record?: { id?: unknown }
}

function describe(data: string): EventDetail {
  try {
    const parsed = JSON.parse(data) as EventPayload
    return {
      action: typeof parsed.action === 'string' ? parsed.action : 'event',
      recordId: typeof parsed.record?.id === 'string' ? parsed.record.id : '',
    }
  } catch {
    return { action: 'event', recordId: '' }
  }
}

export function parseTopics(raw: string): string[] {
  const topics: string[] = []
  for (const part of raw.split(/[\n,]/)) {
    const topic = part.trim()
    if (topic !== '' && !topics.includes(topic)) {
      topics.push(topic)
    }
  }
  return topics
}

export function connectMonitor(options: MonitorOptions): MonitorConnection {
  const source = new EventSource('/api/realtime')
  let closed = false

  const status = (next: MonitorStatus, message?: string): void => {
    if (!closed) {
      options.onStatus(next, message)
    }
  }

  const deliver = (topic: string, event: Event): void => {
    const data = String((event as MessageEvent).data ?? '')
    const detail = describe(data)
    const receivedAt = new Date()
    options.onEvent({
      topic,
      receivedAt: receivedAt.toISOString(),
      action: detail.action,
      recordId: detail.recordId,
      raw: data,
    })
  }

  status('connecting')

  // Topic listeners are registered once. EventSource reconnects send PB_CONNECT again,
  // and adding them there would deliver every event once per reconnect.
  for (const topic of options.topics) {
    source.addEventListener(topic, (message) => {
      if (!closed) {
        deliver(topic, message)
      }
    })
  }

  // Each reconnect sends a new PB_CONNECT. Only the latest subscription POST may change the
  // status or close the stream; a late result from a superseded client is ignored.
  let generation = 0

  source.addEventListener('PB_CONNECT', (event) => {
    if (closed) {
      return
    }
    generation += 1
    const current = generation
    const clientId = parseClientId((event as MessageEvent).data)
    if (clientId === '') {
      status('error', 'The server did not return a client id.')
      return
    }
    apiRequest<null>('/realtime', {
      method: 'POST',
      body: { clientId, subscriptions: options.topics },
    })
      .then(() => {
        if (current === generation) {
          status('live')
        }
      })
      .catch((failure: unknown) => {
        if (current !== generation || closed) {
          return
        }
        const message = failure instanceof Error ? failure.message : 'Subscription failed.'
        status('error', message)
        source.close()
      })
  })

  source.addEventListener('error', () => {
    status('reconnecting')
  })

  return {
    close: () => {
      if (closed) {
        return
      }
      closed = true
      source.close()
      options.onStatus('idle')
    },
  }
}
