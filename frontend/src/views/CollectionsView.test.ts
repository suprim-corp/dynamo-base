import assert from 'node:assert/strict'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { createMemoryHistory, createRouter, type Router } from 'vue-router'
import CollectionsView from './CollectionsView.vue'
import { authState, clearSession } from '../lib/auth'
import type { CollectionRecord } from '../lib/collections'
import {
  jsonResponse,
  mockFetch,
  SAMPLE_POSTS,
  SAMPLE_SUPERUSERS,
  SAMPLE_USERS,
  SETTINGS_RESPONSE,
  type ElementScope,
  type MockHandler,
} from '../test_utils'

const Stub = defineComponent({ template: '<div />' })
interface ApiOptions {
  items: CollectionRecord[]
  deleteFailure?: string
  listFailure?: string
}

function collectionsApi(options: ApiOptions): MockHandler {
  return (url, init) => {
    const method = init?.method ?? 'GET'
    if (url.startsWith('/api/settings')) {
      return jsonResponse(200, SETTINGS_RESPONSE)
    }
    if (url.startsWith('/api/collections') && method === 'GET') {
      if (options.listFailure) {
        return jsonResponse(500, { status: 500, message: options.listFailure, data: {} })
      }
      return jsonResponse(200, {
        page: 1,
        perPage: 1000,
        totalItems: options.items.length,
        totalPages: 1,
        items: options.items,
      })
    }
    if (url.startsWith('/api/collections/') && method === 'DELETE') {
      if (options.deleteFailure) {
        return jsonResponse(400, {
          status: 400,
          message: 'An error occurred while validating the submitted data.',
          data: { collection: { code: 'validation_invalid', message: options.deleteFailure } },
        })
      }
      if (!url.endsWith('/truncate')) {
        const segments = url.split('/')
        const id = segments.pop() ?? ''
        const index = options.items.findIndex((item) => item.id === id)
        if (index >= 0) {
          options.items.splice(index, 1)
        }
      }
      return new Response(null, { status: 204 })
    }
    return undefined
  }
}

interface MountedView {
  wrapper: VueWrapper
  router: Router
}

async function mountView(): Promise<MountedView> {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: Stub },
      { path: '/collections', name: 'collections', component: CollectionsView },
      { path: '/collections/new', name: 'collection-new', component: Stub },
      { path: '/collections/:collection', name: 'collection-edit', component: Stub },
      { path: '/collections/:collection/records', name: 'records', component: Stub },
    ],
  })
  await router.push('/collections')
  await router.isReady()
  const wrapper = mount(CollectionsView, { global: { plugins: [router] } })
  await flushPromises()
  return { wrapper, router }
}

function rowByText(wrapper: VueWrapper, text: string) {
  const rows = wrapper.findAll('tbody tr')
  const row = rows.find((candidate) => {
    const rowText = candidate.text()
    return rowText.includes(text)
  })
  assert.ok(row, `missing row containing ${text}`)
  return row
}

function buttonByText(scope: ElementScope, text: string) {
  const buttons = scope.findAll('button')
  const button = buttons.find((candidate) => {
    const buttonText = candidate.text()
    return buttonText === text
  })
  assert.ok(button, `missing button ${text}`)
  return button
}

async function clickButton(scope: ElementScope, text: string): Promise<void> {
  const button = buttonByText(scope, text)
  await button.trigger('click')
}

beforeEach(() => {
  localStorage.clear()
  clearSession()
  authState.token = 'token'
  authState.expiresAt = Date.now() + 60_000
  authState.record = { id: 'su_1', email: 'admin@example.com' }
})

afterEach(() => {
  vi.unstubAllGlobals()
  clearSession()
})

describe('CollectionsView', () => {
  it('renders collections with types, field counts and app name', async () => {
    mockFetch(collectionsApi({ items: [SAMPLE_POSTS, SAMPLE_USERS, SAMPLE_SUPERUSERS] }))
    const { wrapper } = await mountView()
    const text = wrapper.text()
    assert.match(text, /Test Server/)
    assert.match(text, /posts/)
    assert.match(text, /_superusers/)
    const postRow = rowByText(wrapper, 'posts')
    assert.equal(postRow.findAll('td')[3].text(), '2')
  })

  it('filters by search text and type and shows an empty match state', async () => {
    mockFetch(collectionsApi({ items: [SAMPLE_POSTS, SAMPLE_USERS, SAMPLE_SUPERUSERS] }))
    const { wrapper } = await mountView()
    const search = wrapper.get('#collection-search')
    await search.setValue('posts')
    assert.equal(wrapper.findAll('tbody tr').length, 1)

    await search.setValue('')
    const typeSelect = wrapper.get('#collection-type')
    await typeSelect.setValue('auth')
    assert.equal(wrapper.findAll('tbody tr').length, 2)

    await search.setValue('does-not-exist')
    assert.match(wrapper.text(), /No collections match the current filters\./)
  })

  it('navigates to the editor with the duplicate query', async () => {
    mockFetch(collectionsApi({ items: [SAMPLE_POSTS, SAMPLE_USERS] }))
    const { wrapper, router } = await mountView()
    const row = rowByText(wrapper, 'posts')
    await clickButton(row, 'Duplicate')
    await flushPromises()
    assert.equal(router.currentRoute.value.name, 'collection-new')
    assert.equal(router.currentRoute.value.query.duplicate, 'col_posts')
  })

  it('disables truncate and delete for system collections', async () => {
    mockFetch(collectionsApi({ items: [SAMPLE_SUPERUSERS] }))
    const { wrapper } = await mountView()
    const row = rowByText(wrapper, '_superusers')
    const truncate = buttonByText(row, 'Truncate')
    const remove = buttonByText(row, 'Delete')
    assert.equal((truncate.element as HTMLButtonElement).disabled, true)
    assert.equal((remove.element as HTMLButtonElement).disabled, true)
  })

  it('confirms and deletes a collection', async () => {
    const fetchMock = mockFetch(
      collectionsApi({ items: [SAMPLE_POSTS, SAMPLE_USERS] }),
    )
    const { wrapper } = await mountView()
    const row = rowByText(wrapper, 'posts')
    await clickButton(row, 'Delete')
    const dialog = wrapper.get('[role="dialog"]')
    assert.match(dialog.text(), /Permanently delete the collection "posts"/)
    await clickButton(dialog, 'Cancel')
    const dialogAfterCancel = wrapper.find('[role="dialog"]')
    assert.equal(dialogAfterCancel.exists(), false)

    await clickButton(row, 'Delete')
    const confirmDialog = wrapper.get('[role="dialog"]')
    await clickButton(confirmDialog, 'Delete collection')
    await flushPromises()

    const deleteCall = fetchMock.mock.calls.find((call) => {
      const method = call[1]?.method ?? 'GET'
      return method === 'DELETE' && String(call[0]) === '/api/collections/col_posts'
    })
    assert.ok(deleteCall)
    assert.equal(wrapper.findAll('tbody tr').length, 1)
    assert.match(wrapper.text(), /Deleted collection "posts"\./)
    const dialogAfterDelete = wrapper.find('[role="dialog"]')
    assert.equal(dialogAfterDelete.exists(), false)
  })

  it('confirms truncation without removing the collection', async () => {
    const fetchMock = mockFetch(
      collectionsApi({ items: [SAMPLE_POSTS, SAMPLE_USERS] }),
    )
    const { wrapper } = await mountView()
    const row = rowByText(wrapper, 'posts')
    await clickButton(row, 'Truncate')
    const dialog = wrapper.get('[role="dialog"]')
    assert.match(dialog.text(), /Permanently delete all records in "posts"/)
    await clickButton(dialog, 'Truncate collection')
    await flushPromises()

    const truncateCall = fetchMock.mock.calls.find((call) => {
      const method = call[1]?.method ?? 'GET'
      return method === 'DELETE' && String(call[0]) === '/api/collections/col_posts/truncate'
    })
    assert.ok(truncateCall)
    assert.equal(wrapper.findAll('tbody tr').length, 2)
    assert.match(wrapper.text(), /Removed all records from "posts"\./)
  })

  it('shows delete errors and keeps the collection listed', async () => {
    mockFetch(
      collectionsApi({
        items: [SAMPLE_POSTS, SAMPLE_USERS],
        deleteFailure: 'Collection is referenced by a relation field in authors.',
      }),
    )
    const { wrapper } = await mountView()
    const row = rowByText(wrapper, 'posts')
    await clickButton(row, 'Delete')
    const dialog = wrapper.get('[role="dialog"]')
    await clickButton(dialog, 'Delete collection')
    await flushPromises()
    const alert = wrapper.get('[role="alert"]')
    assert.match(alert.text(), /Collection is referenced by a relation field in authors\./)
    assert.equal(wrapper.findAll('tbody tr').length, 2)
  })

  it('shows a load error with retry', async () => {
    mockFetch(collectionsApi({ items: [], listFailure: 'Collections unavailable.' }))
    const { wrapper } = await mountView()
    const alert = wrapper.get('[role="alert"]')
    assert.match(alert.text(), /Collections unavailable\./)
    assert.match(alert.text(), /Retry/)
  })
})
