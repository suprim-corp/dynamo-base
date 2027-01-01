import assert from 'node:assert/strict'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createMemoryHistory, createRouter, type Router } from 'vue-router'
import { defineComponent } from 'vue'
import RecordsView from './RecordsView.vue'
import type { CollectionRecord } from '../lib/collections'
import type { RecordItem } from '../lib/records'
import {
  jsonResponse,
  mockFetch,
  SETTINGS_RESPONSE,
  type ElementScope,
  type MockHandler,
} from '../test_utils'

export const recordsCollection: CollectionRecord = {
  id: 'col_posts',
  name: 'posts',
  type: 'base',
  fields: [
    { name: 'id', type: 'text', system: true },
    { name: 'title', type: 'text' },
    { name: 'status', type: 'select', values: ['draft', 'published'], maxSelect: 1 },
    {
      name: 'author',
      type: 'relation',
      collectionId: 'col_authors',
      maxSelect: 1,
      displayFields: ['name'],
    },
    { name: 'photo', type: 'file', maxSelect: 1 },
  ],
}

export const sampleRecords: RecordItem[] = [
  {
    id: 'rec1',
    title: 'First post',
    status: 'draft',
    author: 'author1',
    photo: 'one.png',
    created: '2026-01-01T10:00:00.000Z',
    updated: '2026-01-02T10:00:00.000Z',
    expand: { author: { id: 'author1', name: 'Ada Lovelace' } },
  },
  {
    id: 'rec2',
    title: 'Second post',
    status: 'published',
    author: 'author2',
    photo: '',
    created: '2026-01-02T10:00:00.000Z',
    updated: '2026-01-03T10:00:00.000Z',
    expand: { author: { id: 'author2', name: 'Grace Hopper' } },
  },
  {
    id: 'rec3',
    title: 'Third post',
    status: 'draft',
    author: '',
    photo: '',
    created: '2026-01-03T10:00:00.000Z',
    updated: '2026-01-04T10:00:00.000Z',
  },
]

export interface RecordsApiState {
  items: RecordItem[]
  requests: URL[]
  failCursor?: boolean
  listFailure?: string
  collectionFailure?: string
  deleteFailure?: string
}

export function createRecordsState(overrides: Partial<RecordsApiState> = {}): RecordsApiState {
  return {
    items: sampleRecords.map((item) => ({ ...item })),
    requests: [],
    ...overrides,
  }
}

function offsetResponse(state: RecordsApiState, url: URL): Response {
  const page = Number(url.searchParams.get('page') ?? '1')
  const perPage = Number(url.searchParams.get('perPage') ?? '25')
  const start = (page - 1) * perPage
  const items = state.items.slice(start, start + perPage)
  return jsonResponse(200, {
    page,
    perPage,
    totalItems: state.items.length,
    totalPages: Math.max(1, Math.ceil(state.items.length / perPage)),
    items,
  })
}

export function recordsApi(state: RecordsApiState): MockHandler {
  return (url, init) => {
    const parsed = new URL(url, 'http://localhost')
    const path = parsed.pathname
    const method = init?.method ?? 'GET'
    if (path === '/api/settings') {
      return jsonResponse(200, SETTINGS_RESPONSE)
    }
    if (path === '/api/realtime' && method === 'POST') {
      return new Response(null, { status: 204 })
    }
    if (path === '/api/collections/col_posts' && method === 'GET') {
      if (state.collectionFailure) {
        return jsonResponse(500, { status: 500, message: state.collectionFailure, data: {} })
      }
      return jsonResponse(200, recordsCollection)
    }
    if (path === '/api/collections/col_posts/records' && method === 'GET') {
      state.requests.push(parsed)
      if (state.listFailure) {
        return jsonResponse(500, { status: 500, message: state.listFailure, data: {} })
      }
      const params = parsed.searchParams
      const perPage = Number(params.get('perPage') ?? '25')
      if (params.get('fields') === 'id' && perPage === 1) {
        return jsonResponse(200, {
          page: 1,
          perPage: 1,
          totalItems: state.items.length,
          totalPages: Math.max(1, state.items.length),
          items: state.items.slice(0, 1),
        })
      }
      if (params.has('cursor')) {
        const cursor = params.get('cursor') ?? ''
        if (state.failCursor) {
          if (cursor === '') {
            return jsonResponse(400, {
              status: 400,
              message: 'Validation failed.',
              data: { cursor: { code: 'validation_invalid', message: 'Cursor requires an index.' } },
            })
          }
          return offsetResponse(state, parsed)
        }
        const start = cursor === '' ? 0 : Number(cursor.replace('cursor-', ''))
        const end = start + perPage
        const items = state.items.slice(start, end)
        const next = end < state.items.length ? `cursor-${end}` : ''
        return jsonResponse(200, {
          page: 1,
          perPage,
          totalItems: -1,
          totalPages: -1,
          items,
          ...(next ? { nextCursor: next } : {}),
        })
      }
      return offsetResponse(state, parsed)
    }
    if (path.startsWith('/api/collections/col_posts/records/') && method === 'DELETE') {
      if (state.deleteFailure) {
        return jsonResponse(400, { status: 400, message: state.deleteFailure, data: {} })
      }
      const id = path.split('/').pop() ?? ''
      state.items = state.items.filter((item) => item.id !== id)
      return new Response(null, { status: 204 })
    }
    return undefined
  }
}

const Stub = defineComponent({ template: '<div />' })

export interface MountedRecordsView {
  wrapper: VueWrapper
  router: Router
}

export async function mountRecordsView(handler: MockHandler): Promise<MountedRecordsView> {
  const fetchMock = mockFetch(handler)
  void fetchMock
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: Stub },
      { path: '/collections', name: 'collections', component: Stub },
      { path: '/collections/:collection', name: 'collection-edit', component: Stub },
      { path: '/collections/:collection/records', name: 'records', component: RecordsView },
      { path: '/collections/:collection/records/new', name: 'record-new', component: Stub },
      { path: '/collections/:collection/records/:id', name: 'record-edit', component: Stub },
    ],
  })
  await router.push('/collections/col_posts/records')
  await router.isReady()
  const Root = defineComponent({ template: '<RouterView />' })
  const wrapper = mount(Root, { global: { plugins: [router] } })
  await flushPromises()
  return { wrapper, router }
}

export function buttonByText(scope: ElementScope, text: string) {
  const buttons = scope.findAll('button')
  const button = buttons.find((candidate) => candidate.text() === text)
  assert.ok(button, `missing button ${text}`)
  return button
}

export async function clickButton(scope: ElementScope, text: string): Promise<void> {
  const button = buttonByText(scope, text)
  await button.trigger('click')
}

export function listRequests(state: RecordsApiState): URL[] {
  return state.requests.filter((url) => url.searchParams.get('fields') !== 'id')
}

export function countRequests(state: RecordsApiState): URL[] {
  return state.requests.filter((url) => url.searchParams.get('fields') === 'id')
}
