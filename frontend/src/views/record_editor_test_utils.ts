import assert from 'node:assert/strict'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createMemoryHistory, createRouter, type Router } from 'vue-router'
import { defineComponent } from 'vue'
import RecordEditorView from './RecordEditorView.vue'
import type { CollectionRecord } from '../lib/collections'
import type { RecordItem } from '../lib/records'
import {
  jsonResponse,
  mockFetch,
  SETTINGS_RESPONSE,
  type ElementScope,
  type MockHandler,
} from '../test_utils'

export const editorCollection: CollectionRecord = {
  id: 'col_posts',
  name: 'posts',
  type: 'base',
  fields: [
    { name: 'id', type: 'text', system: true, primaryKey: true },
    { name: 'title', type: 'text', required: true },
    { name: 'body', type: 'editor' },
    { name: 'views', type: 'number' },
    { name: 'published', type: 'bool' },
    { name: 'status', type: 'select', values: ['draft', 'published'], maxSelect: 1 },
    { name: 'tags', type: 'select', values: ['news', 'go', 'rust'], maxSelect: 2 },
    { name: 'meta', type: 'json' },
    { name: 'due', type: 'date' },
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

export const authorCollection: CollectionRecord = {
  id: 'col_authors',
  name: 'authors',
  type: 'base',
  fields: [
    { name: 'id', type: 'text', system: true },
    { name: 'name', type: 'text' },
  ],
}

interface PatchError {
  status: number
  body: unknown
}

export interface EditorApiState {
  collection: CollectionRecord
  record: RecordItem | null
  createdRecord?: RecordItem
  updatedRecord?: RecordItem
  recordGets: number
  deletes: number
  lastPostBody?: unknown
  lastPatchBody?: unknown
  patchError?: PatchError
  deleteFailure?: string
  recordGetFailure?: string
  beforeGetRecord?: () => Promise<void>
  fileToken?: string
  fileTokenRequests: number
  targetRequests: number
  currentCollection: () => CollectionRecord | undefined
}

export function createEditorState(overrides: Partial<EditorApiState> = {}): EditorApiState {
  const state: EditorApiState = {
    collection: editorCollection,
    record: null,
    recordGets: 0,
    deletes: 0,
    fileTokenRequests: 0,
    targetRequests: 0,
    currentCollection: () => state.collection,
    ...overrides,
  }
  return state
}

function isCollectionPath(path: string): boolean {
  return path === '/api/collections/col_posts' || path === '/api/collections/col_users'
}

export function editorApi(state: EditorApiState, extra?: MockHandler): MockHandler {
  return (url, init) => {
    const parsed = new URL(url, 'http://localhost')
    const path = parsed.pathname
    const method = init?.method ?? 'GET'
    if (path === '/api/settings') {
      return jsonResponse(200, SETTINGS_RESPONSE)
    }
    if (path === '/api/files/token' && method === 'POST') {
      state.fileTokenRequests += 1
      if (state.fileToken) {
        return jsonResponse(200, { token: state.fileToken })
      }
      return jsonResponse(403, { status: 403, message: 'Forbidden', data: {} })
    }
    if (path === '/api/realtime' && method === 'POST') {
      return new Response(null, { status: 204 })
    }
    if (isCollectionPath(path) && method === 'GET') {
      return jsonResponse(200, state.collection)
    }
    if (path === '/api/collections/col_authors' && method === 'GET') {
      state.targetRequests += 1
      return jsonResponse(200, authorCollection)
    }
    if (path === '/api/collections/col_authors/records' && method === 'GET') {
      state.targetRequests += 1
      return jsonResponse(200, {
        page: 1,
        perPage: 20,
        totalItems: 1,
        totalPages: 1,
        items: [{ id: 'author1', name: 'Ada Lovelace' }],
      })
    }
    if (path === '/api/collections/col_posts/records' && method === 'POST') {
      state.lastPostBody = init?.body
      return jsonResponse(200, state.createdRecord ?? { id: 'rec_new', title: 'Created' })
    }
    if (/^\/api\/collections\/col_[a-z]+\/records\/[^/]+$/.test(path)) {
      const id = path.split('/').pop() ?? ''
      if (method === 'GET') {
        state.recordGets += 1
        const respond = (): Response => {
          if (state.recordGetFailure) {
            return jsonResponse(500, { status: 500, message: state.recordGetFailure, data: {} })
          }
          if (!state.record) {
            return jsonResponse(404, { status: 404, message: 'Not found.', data: {} })
          }
          return jsonResponse(200, { ...state.record, id })
        }
        if (state.beforeGetRecord) {
          return state.beforeGetRecord()
            .then(respond)
        }
        return respond()
      }
      if (method === 'PATCH') {
        state.lastPatchBody = init?.body
        if (state.patchError) {
          return jsonResponse(state.patchError.status, state.patchError.body)
        }
        return jsonResponse(200, state.updatedRecord ?? { ...state.record, id })
      }
      if (method === 'DELETE') {
        state.deletes += 1
        if (state.deleteFailure) {
          return jsonResponse(400, { status: 400, message: state.deleteFailure, data: {} })
        }
        return new Response(null, { status: 204 })
      }
    }
    if (extra) {
      return extra(url, init)
    }
    return undefined
  }
}

const Stub = defineComponent({ template: '<div />' })

export interface MountedEditorView {
  wrapper: VueWrapper
  router: Router
}

export async function mountRecordEditor(
  path: string,
  handler: MockHandler,
): Promise<MountedEditorView> {
  mockFetch(handler)
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: Stub },
      { path: '/collections', name: 'collections', component: Stub },
      { path: '/collections/:collection', name: 'collection-edit', component: Stub },
      { path: '/collections/:collection/records', name: 'records', component: Stub },
      {
        path: '/collections/:collection/records/new',
        name: 'record-new',
        component: RecordEditorView,
      },
      {
        path: '/collections/:collection/records/:id',
        name: 'record-edit',
        component: RecordEditorView,
      },
    ],
  })
  await router.push(path)
  await router.isReady()
  const Root = defineComponent({ template: '<RouterView />' })
  const wrapper = mount(Root, { global: { plugins: [router] } })
  await flushPromises()
  return { wrapper, router }
}

export function fieldScope(wrapper: VueWrapper, name: string) {
  const match = wrapper.findAll('.record-field').find((field) => {
    const label = field.find('label')
    return label.exists() && label.text().includes(name)
  })
  assert.ok(match, `missing field ${name}`)
  return match
}

export function buttonByText(scope: ElementScope, text: string) {
  const button = scope.findAll('button').find((candidate) => candidate.text() === text)
  assert.ok(button, `missing button ${text}`)
  return button
}

export async function clickButton(scope: ElementScope, text: string): Promise<void> {
  const button = buttonByText(scope, text)
  await button.trigger('click')
}

export function jsonBody(raw: unknown): Record<string, unknown> {
  return JSON.parse(String(raw ?? '{}')) as Record<string, unknown>
}
