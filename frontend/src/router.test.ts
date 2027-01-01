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

  it('requires auth for collection routes and resolves collection views', async () => {
    const unauthenticated = createAppRouter(createMemoryHistory())
    await unauthenticated.push('/collections/new')
    assert.equal(unauthenticated.currentRoute.value.name, 'login')
    assert.equal(unauthenticated.currentRoute.value.query.redirect, '/collections/new')

    authState.token = 'token'
    authState.expiresAt = Date.now() + 60_000
    const router = createAppRouter(createMemoryHistory())
    await router.push('/collections')
    assert.equal(router.currentRoute.value.name, 'collections')
    await router.push('/collections/new')
    assert.equal(router.currentRoute.value.name, 'collection-new')
    await router.push('/collections/pbc_posts')
    assert.equal(router.currentRoute.value.name, 'collection-edit')
    assert.equal(router.currentRoute.value.params.collection, 'pbc_posts')
    assert.equal(document.title, 'Edit collection - DynamoBase Admin')
  })

  it('resolves record list and editor routes with auth required', async () => {
    const unauthenticated = createAppRouter(createMemoryHistory())
    await unauthenticated.push('/collections/pbc_posts/records')
    assert.equal(unauthenticated.currentRoute.value.name, 'login')
    assert.equal(
      unauthenticated.currentRoute.value.query.redirect,
      '/collections/pbc_posts/records',
    )

    authState.token = 'token'
    authState.expiresAt = Date.now() + 60_000
    const router = createAppRouter(createMemoryHistory())
    await router.push('/collections/pbc_posts/records')
    assert.equal(router.currentRoute.value.name, 'records')
    assert.equal(router.currentRoute.value.params.collection, 'pbc_posts')
    assert.equal(document.title, 'Records - DynamoBase Admin')

    await router.push('/collections/pbc_posts/records/new')
    assert.equal(router.currentRoute.value.name, 'record-new')
    assert.equal(document.title, 'New record - DynamoBase Admin')

    await router.push('/collections/pbc_posts/records/rec123')
    assert.equal(router.currentRoute.value.name, 'record-edit')
    assert.equal(router.currentRoute.value.params.id, 'rec123')
    assert.equal(document.title, 'Edit record - DynamoBase Admin')
  })
})
