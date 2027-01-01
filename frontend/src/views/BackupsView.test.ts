import assert from 'node:assert/strict'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { authState, clearSession } from '../lib/auth'
import { jsonResponse, mockFetch, SETTINGS_RESPONSE, urlPath } from '../test_utils'
import BackupsView from './BackupsView.vue'

const Stub = defineComponent({ template: '<div />' })
const Root = defineComponent({ template: '<RouterView />' })

const STATUS = {
  table: 'dynamobase',
  supported: true,
  pitrEnabled: true,
  pitrStatus: 'ENABLED',
  earliestRestorableTime: '2027-01-01T00:00:00Z',
  latestRestorableTime: '2027-01-02T00:00:00Z',
  backups: [
    {
      arn: 'arn:aws:dynamodb:us-east-1:1:table/dynamobase/backup/01',
      name: 'nightly',
      status: 'AVAILABLE',
      type: 'USER',
      createdAt: '2027-01-01T03:00:00Z',
      sizeBytes: 5 * 1024 * 1024,
    },
  ],
  restoreGuidance: 'Restore to a new table with AWS.',
}

async function mountBackups() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: Stub },
      { path: '/collections', name: 'collections', component: Stub },
      { path: '/logs', name: 'logs', component: Stub },
      { path: '/backups', name: 'backups', component: BackupsView },
      { path: '/realtime', name: 'realtime', component: Stub },
      { path: '/settings', name: 'settings', component: Stub },
      { path: '/login', name: 'login', component: Stub },
    ],
  })
  await router.push('/backups')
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

function backend(status: unknown, code = 200) {
  mockFetch((url) => {
    const path = urlPath(url)
    if (path === '/api/settings') {
      return jsonResponse(200, SETTINGS_RESPONSE)
    }
    if (path === '/api/backups') {
      return jsonResponse(code, status)
    }
    return undefined
  })
}

describe('BackupsView', () => {
  it('shows PITR state, restorable window, backups and AWS-side restore guidance', async () => {
    backend(STATUS)
    const wrapper = await mountBackups()
    const text = wrapper.text()
    assert.match(text, /Enabled/)
    assert.match(text, /ENABLED/)
    assert.match(text, /nightly/)
    assert.match(text, /5\.0 MB/)
    assert.match(text, /Restore to a new table with AWS\./)
    const buttons = wrapper.findAll('button')
    const restoreButton = buttons.find((button) => /restore/i.test(button.text()))
    assert.equal(restoreButton, undefined)
  })

  it('explains an unsupported endpoint and an empty backup list', async () => {
    backend({
      ...STATUS,
      supported: false,
      message: 'Backups are unavailable on DynamoDB Local.',
      pitrEnabled: false,
      pitrStatus: '',
      earliestRestorableTime: undefined,
      latestRestorableTime: undefined,
      backups: [],
    })
    const wrapper = await mountBackups()
    const text = wrapper.text()
    assert.match(text, /Backups are unavailable on DynamoDB Local\./)
    assert.match(text, /Disabled/)
    assert.match(text, /No on-demand backups found\./)
    assert.match(text, /Not available/)
  })

  it('shows an error with retry when loading fails', async () => {
    backend({ status: 403, message: 'Only superusers can do this.', data: {} }, 403)
    const wrapper = await mountBackups()
    assert.match(wrapper.text(), /Only superusers can do this\./)
    const retry = wrapper.find('.alert .btn-link')
    assert.ok(retry.exists())
  })
})
