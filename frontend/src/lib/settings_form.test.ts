import assert from 'node:assert/strict'
import { describe, it } from 'vitest'
import { ApiError } from './api'
import type { Settings } from './settings'
import {
  buildSettingsPatch,
  isPatchEmpty,
  parseOrigins,
  serverErrorsToForm,
  settingsToForm,
  validateSettingsForm,
} from './settings_form'

const original: Settings = {
  meta: { appName: 'DynamoBase', appURL: 'https://app.example' },
  cors: { allowedOrigins: ['https://a.example'], allowCredentials: false },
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
    mailConfigured: false,
    fileStorageConfigured: false,
    otpConfigured: false,
    totpConfigured: false,
  },
}

describe('settings form', () => {
  it('sends no patch when nothing changed', () => {
    const form = settingsToForm(original)
    assert.equal(isPatchEmpty(buildSettingsPatch(original, form)), true)
  })

  it('sends only the changed fields grouped by section', () => {
    const form = settingsToForm(original)
    form.appName = '  Renamed  '
    form.retentionDays = '14'
    form.allowedOrigins = 'https://a.example\nhttps://b.example'
    const patch = buildSettingsPatch(original, form)
    assert.deepEqual(patch, {
      meta: { appName: 'Renamed' },
      logs: { retentionDays: 14 },
      cors: { allowedOrigins: ['https://a.example', 'https://b.example'] },
    })
  })

  it('sends batch settings under the batch group and validates their ranges', () => {
    const form = settingsToForm(original)
    form.batchEnabled = true
    form.batchMaxRequests = '20'
    assert.deepEqual(buildSettingsPatch(original, form), {
      batch: { enabled: true, maxRequests: 20 },
    })
    form.batchMaxRequests = '101'
    form.batchTimeout = '0'
    const errors = validateSettingsForm(form)
    assert.match(errors.batchMaxRequests ?? '', /between 1 and 100/)
    assert.match(errors.batchTimeout ?? '', /between 1 and 600/)
  })

  it('treats a reordered origin list as a change and dedupes entries', () => {
    assert.deepEqual(parseOrigins('https://a.example, https://a.example\n\nhttps://b.example'), [
      'https://a.example',
      'https://b.example',
    ])
  })

  it('rejects out of range numbers, bad URLs and invalid origins', () => {
    const form = settingsToForm(original)
    form.appURL = 'not a url'
    form.maxBodyBytes = '0'
    form.rateLimitPerMinute = '1.5'
    form.retentionDays = '366'
    form.allowedOrigins = 'https://ok.example\nhttps://bad.example/path'
    const errors = validateSettingsForm(form)
    assert.ok(errors.appURL)
    assert.ok(errors.maxBodyBytes)
    assert.ok(errors.rateLimitPerMinute)
    assert.ok(errors.retentionDays)
    assert.match(errors.allowedOrigins ?? '', /bad\.example\/path/)
  })

  it('rejects wildcard origin combined with credentials', () => {
    const form = settingsToForm(original)
    form.allowedOrigins = '*'
    form.allowCredentials = true
    assert.match(validateSettingsForm(form).allowCredentials ?? '', /Wildcard/)
    form.allowCredentials = false
    assert.equal(validateSettingsForm(form).allowCredentials, undefined)
  })

  it('maps server field paths back to form inputs', () => {
    const error = new ApiError(400, 'Validation failed.', {
      'logs.retentionDays': { code: 'validation', message: 'Must be an integer between 1 and 365.' },
      'cors.allowedOrigins.2': { code: 'validation', message: 'must be scheme://host[:port]' },
    })
    const errors = serverErrorsToForm(error)
    assert.match(errors.retentionDays ?? '', /between 1 and 365/)
    assert.match(errors.allowedOrigins ?? '', /scheme/)
  })
})
