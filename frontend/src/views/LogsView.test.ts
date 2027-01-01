import assert from 'node:assert/strict'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { authState, clearSession } from '../lib/auth'
import { jsonResponse, mockFetch, SETTINGS_RESPONSE, urlPath } from '../test_utils'
import LogsView from './LogsView.vue'

const Stub = defineComponent({ template: '<div />' })
const Root = defineComponent({ template: '<RouterView />' })

function entry(id: string, level: string, message: string) {
  return { id, level, message, created: '2027-01-01T10:00:00Z', path: '/api/x' }
}

async function mountLogs() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: Stub },
      { path: '/collections', name: 'collections', component: Stub },
      { path: '/logs', name: 'logs', component: LogsView },
      { path: '/backups', name: 'backups', component: Stub },
      { path: '/realtime', name: 'realtime', component: Stub },
      { path: '/settings', name: 'settings', component: Stub },
      { path: '/login', name: 'login', component: Stub },
    ],
  })
  await router.push('/logs')
  await router.isReady()
  const wrapper = mount(Root, { global: { plugins: [router] } })
  await flushPromises()
  return wrapper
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

describe('LogsView', () => {
  it('lists entries and shows details as plain text', async () => {
    mockFetch((url) => {
      const path = urlPath(url)
      if (path === '/api/settings') {
        return jsonResponse(200, SETTINGS_RESPONSE)
      }
      if (path === '/api/logs') {
        return jsonResponse(200, {
          items: [
            entry('l1', 'info', 'started'),
            { ...entry('l2', 'error', 'boom'), note: '<img src=x onerror=alert(1)>' },
          ],
        })
      }
      return undefined
    })
    const wrapper = await mountLogs()
    const rows = wrapper.findAll('tbody tr')
    assert.equal(rows.length, 2)
    const buttons = wrapper.findAll('tbody button')
    await buttons[1].trigger('click')
    const detail = wrapper.find('.log-detail')
    assert.ok(detail.exists())
    assert.match(detail.text(), /<img src=x onerror=alert\(1\)>/)
    const injected = wrapper.find('.log-detail img')
    assert.equal(injected.exists(), false)
  })

  it('sends filters and pages through cursors', async () => {
    const requests: string[] = []
    mockFetch((url) => {
      const path = urlPath(url)
      if (path === '/api/settings') {
        return jsonResponse(200, SETTINGS_RESPONSE)
      }
      if (path === '/api/logs') {
        requests.push(url)
        if (url.includes('cursor=next1')) {
          return jsonResponse(200, { items: [entry('l3', 'warn', 'second page')] })
        }
        return jsonResponse(200, {
          items: [entry('l1', 'error', 'first page')],
          nextCursor: 'next1',
        })
      }
      return undefined
    })
    const wrapper = await mountLogs()
    const level = wrapper.find('#log-level')
    await level.setValue('error')
    const form = wrapper.find('form')
    await form.trigger('submit')
    await flushPromises()
    const last = requests[requests.length - 1]
    assert.match(last, /level=error/)
    assert.match(last, /limit=50/)

    const nextButton = wrapper.findAll('.pager button')[1]
    await nextButton.trigger('click')
    await flushPromises()
    assert.match(wrapper.text(), /second page/)
    assert.match(wrapper.text(), /Page 2/)

    const prevButton = wrapper.findAll('.pager button')[0]
    await prevButton.trigger('click')
    await flushPromises()
    assert.match(wrapper.text(), /first page/)
  })

  it('closes the detail panel when paging', async () => {
    mockFetch((url) => {
      const path = urlPath(url)
      if (path === '/api/settings') {
        return jsonResponse(200, SETTINGS_RESPONSE)
      }
      if (path === '/api/logs') {
        if (url.includes('cursor=next1')) {
          return jsonResponse(200, { items: [entry('l3', 'warn', 'second page')] })
        }
        return jsonResponse(200, {
          items: [entry('l1', 'error', 'first page')],
          nextCursor: 'next1',
        })
      }
      return undefined
    })
    const wrapper = await mountLogs()
    const viewButton = wrapper.find('tbody button')
    await viewButton.trigger('click')
    const openDetail = wrapper.find('.log-detail')
    assert.ok(openDetail.exists())

    const nextButton = wrapper.findAll('.pager button')[1]
    await nextButton.trigger('click')
    await flushPromises()
    const afterNext = wrapper.find('.log-detail')
    assert.equal(afterNext.exists(), false)

    const secondView = wrapper.find('tbody button')
    await secondView.trigger('click')
    const prevButton = wrapper.findAll('.pager button')[0]
    await prevButton.trigger('click')
    await flushPromises()
    const afterPrev = wrapper.find('.log-detail')
    assert.equal(afterPrev.exists(), false)
  })

  it('follows cursors past empty pages that the server bounds by scan budget', async () => {
    const cursors: string[] = []
    mockFetch((url) => {
      const path = urlPath(url)
      if (path === '/api/settings') {
        return jsonResponse(200, SETTINGS_RESPONSE)
      }
      if (path === '/api/logs') {
        const match = /cursor=([^&]+)/.exec(url)
        const cursor = match ? match[1] : ''
        cursors.push(cursor)
        if (cursor === '') {
          return jsonResponse(200, { items: [], nextCursor: 'c1' })
        }
        if (cursor === 'c1') {
          return jsonResponse(200, { items: [], nextCursor: 'c2' })
        }
        return jsonResponse(200, { items: [entry('l9', 'info', 'found later')] })
      }
      return undefined
    })
    const wrapper = await mountLogs()
    assert.deepEqual(cursors, ['', 'c1', 'c2'])
    const text = wrapper.text()
    assert.match(text, /found later/)
    assert.equal(text.includes('No log entries match'), false)
  })

  it('stops following empty pages after a bounded number of hops', async () => {
    let calls = 0
    mockFetch((url) => {
      const path = urlPath(url)
      if (path === '/api/settings') {
        return jsonResponse(200, SETTINGS_RESPONSE)
      }
      if (path === '/api/logs') {
        calls += 1
        return jsonResponse(200, { items: [], nextCursor: `c${calls}` })
      }
      return undefined
    })
    const wrapper = await mountLogs()
    assert.equal(calls, 11)
    assert.match(wrapper.text(), /No log entries match these filters\./)
    const next = wrapper.findAll('.pager button')[1]
    assert.equal(next.attributes('disabled'), undefined)
  })

  it('maps server validation errors to the filter fields', async () => {
    mockFetch((url) => {
      const path = urlPath(url)
      if (path === '/api/settings') {
        return jsonResponse(200, SETTINGS_RESPONSE)
      }
      if (path === '/api/logs') {
        return jsonResponse(400, {
          status: 400,
          message: 'An error occurred while validating the submitted data.',
          data: { from: { code: 'validation_invalid', message: 'Must be an RFC3339 timestamp.' } },
        })
      }
      return undefined
    })
    const wrapper = await mountLogs()
    assert.match(wrapper.text(), /Must be an RFC3339 timestamp\./)
    const retry = wrapper.find('.alert .btn-link')
    assert.ok(retry.exists())
  })

  it('shows an empty state when nothing matches', async () => {
    mockFetch((url) => {
      const path = urlPath(url)
      if (path === '/api/settings') {
        return jsonResponse(200, SETTINGS_RESPONSE)
      }
      if (path === '/api/logs') {
        return jsonResponse(200, { items: [] })
      }
      return undefined
    })
    const wrapper = await mountLogs()
    assert.match(wrapper.text(), /No log entries match these filters\./)
  })
})
