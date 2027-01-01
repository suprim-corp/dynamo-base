import { vi } from 'vitest'
import type { CollectionRecord } from './lib/collections'

export function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

export type MockHandler = (
  url: string,
  init?: RequestInit,
) => Response | Promise<Response> | undefined

export interface ScopeElement {
  element: Element
  text(): string
  trigger(event: string): Promise<void>
  find(selector: string): ScopeElement
  setValue(value: unknown): Promise<void>
}

export interface ElementScope {
  findAll(selector: string): ScopeElement[]
}

export function mockFetch(handler: MockHandler) {
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    const response = handler(url, init)
    if (response === undefined) {
      return Promise.resolve(
        jsonResponse(404, { status: 404, message: 'Not found.', data: {} }),
      )
    }
    return Promise.resolve(response)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

export function requestJSON(init?: RequestInit): Record<string, unknown> {
  return JSON.parse(String(init?.body ?? '{}')) as Record<string, unknown>
}

export function urlPath(url: string): string {
  const parts = url.split('?')
  return parts[0]
}

export const SETTINGS_RESPONSE = {
  meta: { appName: 'Test Server', appURL: 'http://localhost:8090' },
  services: {
    mailConfigured: false,
    fileStorageConfigured: false,
    otpConfigured: false,
    totpConfigured: false,
  },
}

export const EMPTY_LIST = {
  page: 1,
  perPage: 30,
  totalItems: 0,
  totalPages: 0,
  items: [],
}

export const SAMPLE_POSTS: CollectionRecord = {
  id: 'col_posts',
  name: 'posts',
  type: 'base',
  fields: [
    { name: 'id', type: 'text', system: true },
    { name: 'title', type: 'text' },
  ],
}

export const SAMPLE_USERS: CollectionRecord = {
  id: 'pbc_users',
  name: 'users',
  type: 'auth',
  fields: [{ name: 'email', type: 'email', system: true }],
}

export const SAMPLE_SUPERUSERS: CollectionRecord = {
  id: 'pbc_superusers',
  name: '_superusers',
  type: 'auth',
  system: true,
  fields: [],
}

export class FakeEventSource {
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
    const event = { data: typeof data === 'string' ? data : JSON.stringify(data) } as MessageEvent
    for (const listener of this.listeners.get(type) ?? []) {
      listener(event)
    }
  }

  close(): void {
    this.closed = true
  }
}

export function installFakeEventSource(): void {
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
}
