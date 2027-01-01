import assert from 'node:assert/strict'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { authState, clearSession } from '../lib/auth'
import HomeView from './HomeView.vue'

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

type MockResponse = {
  status: number
  body: unknown
}

function mockFetch(responses: Record<string, MockResponse>) {
  const fetchMock = vi.fn((input: RequestInfo | URL) => {
    const url = String(input)
    const path = url.split('?')[0]
    const entries = Object.entries(responses)
    const match = entries.find(([key]) => path === `/api${key}`)
    const response = match ? match[1] : { status: 404, body: { message: 'Not found.', data: {} } }
    return Promise.resolve(jsonResponse(response.status, response.body))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

async function mountHome() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: HomeView },
      { path: '/collections', name: 'collections', component: HomeView },
      { path: '/logs', name: 'logs', component: HomeView },
      { path: '/backups', name: 'backups', component: HomeView },
      { path: '/realtime', name: 'realtime', component: HomeView },
      { path: '/settings', name: 'settings', component: HomeView },
      { path: '/login', name: 'login', component: HomeView },
    ],
  })
  await router.push('/')
  await router.isReady()
  const wrapper = mount(HomeView, { global: { plugins: [router] } })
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

describe('HomeView', () => {
  it('renders health, collection count, application and services', async () => {
    mockFetch({
      '/health': { status: 200, body: { code: 200, message: 'API is healthy.', data: {} } },
      '/settings': {
        status: 200,
        body: {
          meta: { appName: 'My App', appURL: 'https://app.example' },
          services: {
            mailConfigured: true,
            fileStorageConfigured: false,
            otpConfigured: true,
            totpConfigured: false,
          },
        },
      },
      '/collections': {
        status: 200,
        body: { page: 1, perPage: 1, totalItems: 7, totalPages: 7, items: [] },
      },
    })

    const wrapper = await mountHome()
    const text = wrapper.text()

    assert.match(text, /My App/)
    assert.match(text, /Healthy/)
    assert.match(text, /https:\/\/app\.example/)
    assert.match(text, /admin@example\.com/)
    assert.match(text, /Mail delivery\s*Configured/)
    assert.match(text, /7/)
  })

  it('shows an error with retry when a request fails', async () => {
    mockFetch({
      '/health': { status: 200, body: { code: 200, message: 'API is healthy.', data: {} } },
      '/settings': { status: 500, body: { status: 500, message: 'Settings unavailable.', data: {} } },
      '/collections': {
        status: 200,
        body: { page: 1, perPage: 1, totalItems: 0, totalPages: 0, items: [] },
      },
    })

    const wrapper = await mountHome()
    const alert = wrapper.get('[role="alert"]')

    assert.match(alert.text(), /Settings unavailable\./)
    assert.match(alert.text(), /Retry/)
  })
})
