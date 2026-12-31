import assert from 'node:assert/strict'
import { afterEach, beforeEach, describe, it } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import { authState, clearSession } from './lib/auth'
import { createAppRouter } from './router'

beforeEach(() => {
  localStorage.clear()
  clearSession()
})

afterEach(() => {
  clearSession()
})

describe('router guards', () => {
  it('redirects unauthenticated visitors to login with a redirect target', async () => {
    const router = createAppRouter(createMemoryHistory())
    await router.push('/')
    await router.isReady()

    assert.equal(router.currentRoute.value.name, 'login')
    assert.equal(router.currentRoute.value.query.redirect, '/')
  })

  it('sends authenticated visitors away from the login page', async () => {
    authState.token = 'token'
    authState.expiresAt = Date.now() + 60_000
    const router = createAppRouter(createMemoryHistory())

    await router.push('/login')

    assert.equal(router.currentRoute.value.name, 'home')
  })

  it('treats an expired session as unauthenticated', async () => {
    authState.token = 'token'
    authState.expiresAt = Date.now() - 1000
    const router = createAppRouter(createMemoryHistory())

    await router.push('/')

    assert.equal(router.currentRoute.value.name, 'login')
  })
})
