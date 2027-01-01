import assert from 'node:assert/strict'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { authState, clearSession } from '../lib/auth'
import {
  FakeEventSource,
  installFakeEventSource,
  jsonResponse,
  mockFetch,
  requestJSON,
  SETTINGS_RESPONSE,
  urlPath,
} from '../test_utils'
import RealtimeView from './RealtimeView.vue'

const Stub = defineComponent({ template: '<div />' })
const Root = defineComponent({ template: '<RouterView />' })

async function mountMonitor() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: Stub },
      { path: '/collections', name: 'collections', component: Stub },
      { path: '/logs', name: 'logs', component: Stub },
      { path: '/backups', name: 'backups', component: Stub },
      { path: '/realtime', name: 'realtime', component: RealtimeView },
      { path: '/settings', name: 'settings', component: Stub },
      { path: '/login', name: 'login', component: Stub },
    ],
  })
  await router.push('/realtime')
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
  installFakeEventSource()
})

afterEach(() => {
  vi.unstubAllGlobals()
  clearSession()
})

async function connect(wrapper: Awaited<ReturnType<typeof mountMonitor>>, topics: string) {
  const input = wrapper.find('#monitor-topics')
  await input.setValue(topics)
  const form = wrapper.find('form')
  await form.trigger('submit')
  await flushPromises()
}

function toolbarButton(wrapper: Awaited<ReturnType<typeof mountMonitor>>, pattern: RegExp) {
  const buttons = wrapper.findAll('.filter-bar button')
  return buttons.find((button) => pattern.test(button.text()))
}

function stubApi(subscriptions: Array<Record<string, unknown>>) {
  mockFetch((url, init) => {
    const path = urlPath(url)
    if (path === '/api/settings') {
      return jsonResponse(200, SETTINGS_RESPONSE)
    }
    if (path === '/api/realtime' && init?.method === 'POST') {
      subscriptions.push(requestJSON(init))
      return new Response(null, { status: 204 })
    }
    return undefined
  })
}

describe('RealtimeView', () => {
  it('requires a topic before connecting', async () => {
    stubApi([])
    const wrapper = await mountMonitor()
    await connect(wrapper, '   ')
    assert.match(wrapper.text(), /Enter at least one topic/)
    assert.equal(FakeEventSource.instances.length, 0)
  })

  it('subscribes with the client id and lists incoming events', async () => {
    const subscriptions: Array<Record<string, unknown>> = []
    stubApi(subscriptions)
    const wrapper = await mountMonitor()
    await connect(wrapper, 'posts, posts/abc')
    const source = FakeEventSource.instances[0]
    source.emit('PB_CONNECT', { clientId: 'client-1' })
    await flushPromises()
    assert.deepEqual(subscriptions, [{ clientId: 'client-1', subscriptions: ['posts', 'posts/abc'] }])
    assert.match(wrapper.text(), /Live/)

    source.emit('posts', { action: 'create', record: { id: 'rec1', title: 'Hi' } })
    await flushPromises()
    const items = wrapper.findAll('.event-item')
    assert.equal(items.length, 1)
    assert.match(items[0].text(), /create/)
    assert.match(items[0].text(), /rec1/)
  })

  it('does not duplicate events after the stream reconnects', async () => {
    stubApi([])
    const wrapper = await mountMonitor()
    await connect(wrapper, 'posts')
    const source = FakeEventSource.instances[0]
    source.emit('PB_CONNECT', { clientId: 'client-1' })
    await flushPromises()
    source.emit('PB_CONNECT', { clientId: 'client-2' })
    await flushPromises()
    source.emit('posts', { action: 'create', record: { id: 'rec1' } })
    await flushPromises()
    assert.equal(wrapper.findAll('.event-item').length, 1)
  })

  it('pauses the feed, clears events and disconnects', async () => {
    stubApi([])
    const wrapper = await mountMonitor()
    await connect(wrapper, 'posts')
    const source = FakeEventSource.instances[0]
    source.emit('PB_CONNECT', { clientId: 'client-1' })
    await flushPromises()
    source.emit('posts', { action: 'update', record: { id: 'a' } })
    await flushPromises()

    const pause = toolbarButton(wrapper, /Pause feed/)
    assert.ok(pause)
    await pause.trigger('click')
    source.emit('posts', { action: 'update', record: { id: 'b' } })
    await flushPromises()
    assert.equal(wrapper.findAll('.event-item').length, 1)

    const clear = toolbarButton(wrapper, /^Clear$/)
    assert.ok(clear)
    await clear.trigger('click')
    assert.equal(wrapper.findAll('.event-item').length, 0)

    const disconnect = toolbarButton(wrapper, /^Disconnect$/)
    assert.ok(disconnect)
    await disconnect.trigger('click')
    assert.equal(source.closed, true)
    assert.match(wrapper.text(), /Not connected/)
  })

  it('ignores a late result from a superseded subscription', async () => {
    const pending: Array<(response: Response) => void> = []
    mockFetch((url, init) => {
      const path = urlPath(url)
      if (path === '/api/settings') {
        return jsonResponse(200, SETTINGS_RESPONSE)
      }
      if (path === '/api/realtime' && init?.method === 'POST') {
        return new Promise<Response>((resolve) => {
          pending.push(resolve)
        })
      }
      return undefined
    })
    const wrapper = await mountMonitor()
    await connect(wrapper, 'posts')
    const source = FakeEventSource.instances[0]
    source.emit('PB_CONNECT', { clientId: 'client-1' })
    await flushPromises()
    source.emit('PB_CONNECT', { clientId: 'client-2' })
    await flushPromises()
    assert.equal(pending.length, 2)

    const [resolveFirst, resolveSecond] = pending
    resolveSecond(new Response(null, { status: 204 }))
    await flushPromises()
    resolveFirst(jsonResponse(403, { status: 403, message: 'Old client.', data: {} }))
    await flushPromises()

    assert.equal(source.closed, false)
    assert.match(wrapper.text(), /Live/)
    assert.doesNotMatch(wrapper.text(), /Old client\./)
  })

  it('reports a rejected subscription', async () => {
    mockFetch((url, init) => {
      const path = urlPath(url)
      if (path === '/api/settings') {
        return jsonResponse(200, SETTINGS_RESPONSE)
      }
      if (path === '/api/realtime' && init?.method === 'POST') {
        return jsonResponse(403, { status: 403, message: 'Forbidden topic.', data: {} })
      }
      return undefined
    })
    const wrapper = await mountMonitor()
    await connect(wrapper, 'secret')
    const source = FakeEventSource.instances[0]
    source.emit('PB_CONNECT', { clientId: 'client-1' })
    await flushPromises()
    assert.match(wrapper.text(), /Forbidden topic\./)
    assert.equal(source.closed, true)
  })

  it('closes the connection when the page is left', async () => {
    stubApi([])
    const wrapper = await mountMonitor()
    await connect(wrapper, 'posts')
    const source = FakeEventSource.instances[0]
    wrapper.unmount()
    assert.equal(source.closed, true)
  })
})
