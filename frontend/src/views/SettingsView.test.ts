import assert from 'node:assert/strict'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { authState, clearSession } from '../lib/auth'
import { jsonResponse, mockFetch, requestJSON, urlPath } from '../test_utils'
import SettingsView from './SettingsView.vue'

const Stub = defineComponent({ template: '<div />' })
const Root = defineComponent({ template: '<RouterView />' })

const SETTINGS = {
  meta: { appName: 'Acme', appURL: 'https://acme.example' },
  cors: { allowedOrigins: ['https://acme.example'], allowCredentials: false },
  limits: { maxBodyBytes: 4194304, maxUploadBodyBytes: 67108864 },
  logs: { enabled: true, retentionDays: 30 },
  auth: {
    tokenTTLSeconds: 1209600,
    cooldownSeconds: 60,
    rateLimitPerMinute: 10,
    maxChallengeAttempts: 5,
  },
  batch: { enabled: false, maxRequests: 50, timeout: 3, maxBodySize: 134217728 },
  services: {
    mailConfigured: true,
    fileStorageConfigured: false,
    otpConfigured: true,
    totpConfigured: false,
  },
}

async function mountSettings() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: Stub },
      { path: '/collections', name: 'collections', component: Stub },
      { path: '/logs', name: 'logs', component: Stub },
      { path: '/backups', name: 'backups', component: Stub },
      { path: '/realtime', name: 'realtime', component: Stub },
      { path: '/settings', name: 'settings', component: SettingsView },
      { path: '/login', name: 'login', component: Stub },
    ],
  })
  await router.push('/settings')
  await router.isReady()
  const wrapper = mount(Root, { global: { plugins: [router] } })
  await flushPromises()
  return wrapper
}

async function submitForm(wrapper: Awaited<ReturnType<typeof mountSettings>>): Promise<void> {
  const form = wrapper.find('form')
  await form.trigger('submit')
  await flushPromises()
}

async function typeInto(
  wrapper: Awaited<ReturnType<typeof mountSettings>>,
  selector: string,
  value: string,
): Promise<void> {
  const input = wrapper.find(selector)
  await input.setValue(value)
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

describe('SettingsView', () => {
  it('loads settings, shows integration status and never renders secrets', async () => {
    mockFetch((url) => {
      if (urlPath(url) === '/api/settings') {
        return jsonResponse(200, SETTINGS)
      }
      return undefined
    })
    const wrapper = await mountSettings()
    const nameInput = wrapper.find('#set-app-name')
    const name = nameInput.element as HTMLInputElement
    assert.equal(name.value, 'Acme')
    const text = wrapper.text()
    assert.match(text, /Mail delivery\s*Configured/)
    assert.match(text, /File storage\s*Not configured/)
    const passwordInput = wrapper.find('input[type="password"]')
    assert.equal(passwordInput.exists(), false)
    const save = wrapper.find('button[type="submit"]')
    assert.equal(save.attributes('disabled'), '')
  })

  it('patches only the changed fields and shows the saved message', async () => {
    const bodies: Array<Record<string, unknown>> = []
    mockFetch((url, init) => {
      if (urlPath(url) !== '/api/settings') {
        return undefined
      }
      if (init?.method === 'PATCH') {
        bodies.push(requestJSON(init))
        return jsonResponse(200, { ...SETTINGS, logs: { enabled: true, retentionDays: 14 } })
      }
      return jsonResponse(200, SETTINGS)
    })
    const wrapper = await mountSettings()
    await typeInto(wrapper, '#set-retention', '14')
    await submitForm(wrapper)
    assert.deepEqual(bodies, [{ logs: { retentionDays: 14 } }])
    assert.match(wrapper.text(), /Settings saved\./)
  })

  it('blocks invalid input locally and maps server errors to the field', async () => {
    let patches = 0
    mockFetch((url, init) => {
      if (urlPath(url) !== '/api/settings') {
        return undefined
      }
      if (init?.method === 'PATCH') {
        patches += 1
        return jsonResponse(400, {
          status: 400,
          message: 'An error occurred while validating the submitted data.',
          data: {
            'auth.tokenTTLSeconds': {
              code: 'validation_invalid',
              message: 'Must be a positive integer number of seconds.',
            },
          },
        })
      }
      return jsonResponse(200, SETTINGS)
    })
    const wrapper = await mountSettings()
    await typeInto(wrapper, '#set-rate', '0')
    await submitForm(wrapper)
    assert.equal(patches, 0)
    assert.match(wrapper.text(), /Rate limit must be a whole number/)

    await typeInto(wrapper, '#set-rate', '10')
    await typeInto(wrapper, '#set-ttl', '5')
    await submitForm(wrapper)
    assert.equal(patches, 1)
    assert.match(wrapper.text(), /Must be a positive integer number of seconds\./)
  })

  it('shows a retry when settings fail to load', async () => {
    mockFetch(() => jsonResponse(500, { status: 500, message: 'Boom.', data: {} }))
    const wrapper = await mountSettings()
    assert.match(wrapper.text(), /Boom\./)
    const retry = wrapper.find('.btn-link')
    assert.ok(retry.exists())
  })
})
