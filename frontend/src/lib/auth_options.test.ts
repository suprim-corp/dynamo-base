import assert from 'node:assert/strict'
import { describe, it } from 'vitest'
import {
  authOptionsFromCollection,
  emptyAuthOptions,
  emptyProvider,
  splitWords,
  supportsOAuth2,
} from './auth_options'
import { authOptionsPayload, validateAuthOptions } from './auth_options_payload'
import { buildCreatePayload, duplicateCollectionForm } from './collection_form'

describe('auth options', () => {
  it('reads collection options and falls back to defaults', () => {
    const state = authOptionsFromCollection({
      passwordAuth: { enabled: true, identityFields: ['email', 'username'] },
      otp: { enabled: true, duration: 120, length: 6 },
      mfa: { enabled: false },
      oauth2: {
        enabled: true,
        providers: [
          {
            name: 'github',
            clientId: 'abc',
            clientSecretEnv: 'GH_SECRET',
            authURL: 'https://github.com/login/oauth/authorize',
            tokenURL: 'https://github.com/login/oauth/access_token',
            userInfoURL: 'https://api.github.com/user',
            scopes: ['read:user', 'user:email'],
          },
        ],
      },
    })
    assert.equal(state.identityFields, 'email, username')
    assert.equal(state.otpDuration, '120')
    assert.equal(state.mfaDuration, '600')
    assert.equal(state.providers[0].scopes, 'read:user user:email')
    assert.equal(state.providers[0].pkce, true)
  })

  it('never puts a client secret value in the payload', () => {
    const state = emptyAuthOptions()
    state.oauth2Enabled = true
    state.providers = [
      {
        ...emptyProvider(),
        name: 'github',
        clientId: 'abc',
        clientSecretEnv: 'GH_SECRET',
        authURL: 'https://github.com/a',
        tokenURL: 'https://github.com/t',
        userInfoURL: 'https://api.github.com/u',
        scopes: 'read:user, user:email',
      },
    ]
    const payload = authOptionsPayload(state)
    const provider = (payload.oauth2 as { providers: Record<string, unknown>[] }).providers[0]
    assert.equal('clientSecret' in provider, false)
    assert.equal(provider.clientSecretEnv, 'GH_SECRET')
    assert.deepEqual(provider.scopes, ['read:user', 'user:email'])
  })

  it('requires MFA to have at least two enabled methods', () => {
    const state = emptyAuthOptions()
    state.mfaEnabled = true
    assert.match(validateAuthOptions(state)['mfa.enabled'] ?? '', /at least 2/)
    state.otpEnabled = true
    assert.equal(validateAuthOptions(state)['mfa.enabled'], undefined)
  })

  it('validates OTP ranges, provider fields and duplicate names', () => {
    const state = emptyAuthOptions()
    state.otpEnabled = true
    state.otpDuration = '5'
    state.otpLength = '12'
    state.oauth2Enabled = true
    state.providers = [
      { ...emptyProvider(), name: 'a b', authURL: 'ftp://x' },
      { ...emptyProvider(), name: 'dup', clientSecretEnv: '1BAD' },
      { ...emptyProvider(), name: 'dup' },
    ]
    const errors = validateAuthOptions(state)
    assert.ok(errors['otp.duration'])
    assert.ok(errors['otp.length'])
    assert.ok(errors['oauth2.providers.0.name'])
    assert.ok(errors['oauth2.providers.0.authURL'])
    assert.ok(errors['oauth2.providers.1.clientSecretEnv'])
    assert.match(errors['oauth2.providers.2.name'] ?? '', /already registered/)
  })

  it('accepts a preset provider that relies on server default URLs', () => {
    const state = authOptionsFromCollection({
      oauth2: {
        enabled: true,
        providers: [{ name: 'github', clientId: 'abc', clientSecretEnv: 'GH_SECRET' }],
      },
    })
    assert.deepEqual(validateAuthOptions(state), {})
    const payload = authOptionsPayload(state)
    const provider = (payload.oauth2 as { providers: Record<string, unknown>[] }).providers[0]
    assert.equal('scopes' in provider, false)
  })

  it('still requires URLs for a provider without preset defaults', () => {
    const state = emptyAuthOptions()
    state.oauth2Enabled = true
    state.providers = [
      { ...emptyProvider(), name: 'custom', clientId: 'id', clientSecretEnv: 'CUSTOM_SECRET' },
    ]
    const errors = validateAuthOptions(state)
    assert.ok(errors['oauth2.providers.0.authURL'])
    assert.ok(errors['oauth2.providers.0.tokenURL'])
    assert.ok(errors['oauth2.providers.0.userInfoURL'])
  })

  it('sends null scopes only when stored scopes were cleared', () => {
    const state = authOptionsFromCollection({
      oauth2: {
        enabled: true,
        providers: [
          {
            name: 'github',
            clientId: 'abc',
            clientSecretEnv: 'GH_SECRET',
            scopes: ['read:user'],
          },
        ],
      },
    })
    state.providers[0].scopes = ''
    const payload = authOptionsPayload(state)
    const provider = (payload.oauth2 as { providers: Record<string, unknown>[] }).providers[0]
    assert.equal(provider.scopes, null)
  })

  it('keeps an explicit empty scopes list distinct from absent scopes', () => {
    const stored = authOptionsFromCollection({
      oauth2: {
        enabled: true,
        providers: [{ name: 'github', clientId: 'a', clientSecretEnv: 'GH_SECRET', scopes: [] }],
      },
    })
    assert.equal(stored.providers[0].noScopes, true)
    const kept = authOptionsPayload(stored)
    const keptProvider = (kept.oauth2 as { providers: Record<string, unknown>[] }).providers[0]
    assert.deepEqual(keptProvider.scopes, [])

    const absent = authOptionsFromCollection({
      oauth2: {
        enabled: true,
        providers: [{ name: 'github', clientId: 'a', clientSecretEnv: 'GH_SECRET' }],
      },
    })
    assert.equal(absent.providers[0].noScopes, false)
    const omitted = authOptionsPayload(absent)
    const omittedProvider = (omitted.oauth2 as { providers: Record<string, unknown>[] })
      .providers[0]
    assert.equal('scopes' in omittedProvider, false)
  })

  it('round-trips an explicit empty scopes list through a duplicate', () => {
    const source = {
      id: 'col_members',
      name: 'members',
      type: 'auth',
      fields: [],
      oauth2: {
        enabled: true,
        providers: [{ name: 'github', clientId: 'a', clientSecretEnv: 'GH_SECRET', scopes: [] }],
      },
    }
    const form = duplicateCollectionForm(source)
    const payload = buildCreatePayload(form)
    const provider = (payload.oauth2 as { providers: Record<string, unknown>[] }).providers[0]
    assert.deepEqual(provider.scopes, [])
  })

  it('switches back to defaults when "no scopes" is cleared', () => {
    const state = authOptionsFromCollection({
      oauth2: {
        enabled: true,
        providers: [{ name: 'github', clientId: 'a', clientSecretEnv: 'GH_SECRET', scopes: [] }],
      },
    })
    state.providers[0].noScopes = false
    const payload = authOptionsPayload(state)
    const provider = (payload.oauth2 as { providers: Record<string, unknown>[] }).providers[0]
    assert.equal(provider.scopes, null)
  })

  it('does not validate provider credentials while OAuth2 is disabled', () => {
    const state = emptyAuthOptions()
    state.oauth2Enabled = false
    state.providers = [{ ...emptyProvider(), name: 'draft' }]
    assert.deepEqual(validateAuthOptions(state), {})
    state.providers = [{ ...emptyProvider(), name: 'bad name' }]
    assert.ok(validateAuthOptions(state)['oauth2.providers.0.name'])
  })

  it('omits OAuth2 entirely when the collection does not support it', () => {
    const state = emptyAuthOptions()
    state.oauth2Enabled = true
    const payload = authOptionsPayload(state, false)
    assert.equal('oauth2' in payload, false)
    assert.equal(validateAuthOptions(state, false)['oauth2.providers'], undefined)
    assert.equal(supportsOAuth2('_superusers'), false)
    assert.equal(supportsOAuth2('users'), true)
  })

  it('requires a provider when OAuth2 is enabled', () => {
    const state = emptyAuthOptions()
    state.oauth2Enabled = true
    assert.ok(validateAuthOptions(state)['oauth2.providers'])
  })

  it('splits words on commas and whitespace without duplicates', () => {
    assert.deepEqual(splitWords('email, username  email'), ['email', 'username'])
  })
})
