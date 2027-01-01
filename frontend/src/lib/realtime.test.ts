import assert from 'node:assert/strict'
import { afterEach, describe, it, vi } from 'vitest'
import { connectRealtime } from './realtime'
import { jsonResponse, mockFetch, requestJSON } from '../test_utils'

class FakeEventSource {
  static instances: FakeEventSource[] = []
  readonly url: string
  closed = false
  private listeners = new Map<string, Array<(event: Event) => void>>()

  constructor(url: string) {
    this.url = url
    FakeEventSource.instances.push(this)
  }

  addEventListener(type: string, listener: (event: Event) => void): void {
    const list = this.listeners.get(type) ?? []
    list.push(listener)
    this.listeners.set(type, list)
  }

  emit(type: string, data: unknown): void {
    const event = { data: JSON.stringify(data) } as MessageEvent
    for (const listener of this.listeners.get(type) ?? []) {
      listener(event)
    }
  }

  close(): void {
    this.closed = true
  }
}

function installEventSource(): void {
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
}

async function flush(): Promise<void> {
  for (let i = 0; i < 10; i += 1) {
    await Promise.resolve()
  }
}

afterEach(() => {
  vi.unstubAllGlobals()
  FakeEventSource.instances = []
})

describe('connectRealtime', () => {
  it('connects, subscribes after PB_CONNECT and forwards topic events', async () => {
    installEventSource()
    const fetchMock = mockFetch((url, init) => {
      if (url === '/api/realtime' && init?.method === 'POST') {
        return new Response(null, { status: 204 })
      }
      return undefined
    })
    const statuses: string[] = []
    const events: unknown[] = []
    const connection = connectRealtime({
      topic: 'col_posts/*',
      onEvent: (change) => events.push(change),
      onStatus: (status) => statuses.push(status),
    })
    const source = FakeEventSource.instances[0]
    assert.ok(source)
    assert.equal(source.url, '/api/realtime')
    assert.deepEqual(statuses, ['connecting'])

    source.emit('PB_CONNECT', { clientId: 'client-1' })
    await flush()
    assert.equal(fetchMock.mock.calls.length, 1)
    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    assert.equal(init.method, 'POST')
    assert.deepEqual(requestJSON(init), {
      clientId: 'client-1',
      subscriptions: ['col_posts/*'],
    })
    assert.equal(statuses.at(-1), 'live')

    source.emit('col_posts/*', {
      action: 'update',
      record: { id: 'rec1', title: 'Changed' },
    })
    source.emit('col_posts/*', { action: 'bad', record: {} })
    source.emit('col_posts/*', 'not-json')
    assert.deepEqual(events, [
      { action: 'update', record: { id: 'rec1', title: 'Changed' } },
    ])

    connection.close()
    assert.equal(source.closed, true)
    assert.equal(statuses.at(-1), 'stopped')
  })

  it('reports an error when subscribe fails and closes the stream', async () => {
    installEventSource()
    mockFetch((url, init) => {
      if (url === '/api/realtime' && init?.method === 'POST') {
        return jsonResponse(403, { status: 403, message: 'Forbidden', data: {} })
      }
      return undefined
    })
    const statuses: string[] = []
    connectRealtime({
      topic: 'col_posts/*',
      onEvent: () => undefined,
      onStatus: (status) => statuses.push(status),
    })
    const source = FakeEventSource.instances[0]
    source.emit('PB_CONNECT', { clientId: 'client-1' })
    await flush()
    assert.equal(statuses.at(-1), 'error')
    assert.equal(source.closed, true)
  })

  it('keeps the live stream when a superseded subscription fails late', async () => {
    installEventSource()
    const pending: Array<(response: Response) => void> = []
    mockFetch((url, init) => {
      if (url === '/api/realtime' && init?.method === 'POST') {
        return new Promise<Response>((resolve) => {
          pending.push(resolve)
        })
      }
      return undefined
    })
    const statuses: string[] = []
    connectRealtime({
      topic: 'col_posts/*',
      onEvent: () => undefined,
      onStatus: (status) => statuses.push(status),
    })
    const source = FakeEventSource.instances[0]
    source.emit('PB_CONNECT', { clientId: 'client-1' })
    source.emit('PB_CONNECT', { clientId: 'client-2' })
    await flush()
    assert.equal(pending.length, 2)

    const [resolveFirst, resolveSecond] = pending
    resolveSecond(new Response(null, { status: 204 }))
    await flush()
    resolveFirst(jsonResponse(403, { status: 403, message: 'Old', data: {} }))
    await flush()

    assert.equal(source.closed, false)
    assert.equal(statuses.at(-1), 'live')
    assert.equal(statuses.includes('error'), false)
  })

  it('marks the status as reconnecting on transport errors', () => {
    installEventSource()
    const statuses: string[] = []
    connectRealtime({
      topic: 'col_posts/*',
      onEvent: () => undefined,
      onStatus: (status) => statuses.push(status),
    })
    const source = FakeEventSource.instances[0]
    source.emit('open', {})
    source.emit('error', {})
    assert.deepEqual(statuses, ['connecting', 'connecting', 'reconnecting'])
  })
})
