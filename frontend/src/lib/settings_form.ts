import { ApiError, fieldErrors } from './api'
import type { Settings, SettingsPatch } from './settings'

export interface SettingsForm {
  appName: string
  appURL: string
  allowedOrigins: string
  allowCredentials: boolean
  maxBodyBytes: string
  maxUploadBodyBytes: string
  logsEnabled: boolean
  retentionDays: string
  tokenTTLSeconds: string
  cooldownSeconds: string
  rateLimitPerMinute: string
  maxChallengeAttempts: string
  batchEnabled: boolean
  batchMaxRequests: string
  batchTimeout: string
  batchMaxBodySize: string
}

export type SettingsFormErrors = Partial<Record<keyof SettingsForm, string>>

interface NumericRule {
  key: keyof SettingsForm
  label: string
  min: number
  max: number
}

const MAX_BODY_BYTES = 1 << 30
const MAX_UPLOAD_BYTES = 5 * (1 << 30)

const NUMERIC_RULES: NumericRule[] = [
  { key: 'maxBodyBytes', label: 'Max body bytes', min: 1, max: MAX_BODY_BYTES },
  { key: 'maxUploadBodyBytes', label: 'Max upload body bytes', min: 1, max: MAX_UPLOAD_BYTES },
  { key: 'retentionDays', label: 'Retention days', min: 1, max: 365 },
  { key: 'tokenTTLSeconds', label: 'Token lifetime', min: 1, max: 10 * 365 * 24 * 60 * 60 },
  { key: 'cooldownSeconds', label: 'Request cooldown', min: 1, max: 7 * 24 * 60 * 60 },
  { key: 'rateLimitPerMinute', label: 'Rate limit', min: 1, max: 100000 },
  { key: 'maxChallengeAttempts', label: 'Challenge attempts', min: 1, max: 100 },
  { key: 'batchMaxRequests', label: 'Max batch requests', min: 1, max: 100 },
  { key: 'batchTimeout', label: 'Batch timeout', min: 1, max: 600 },
  { key: 'batchMaxBodySize', label: 'Batch body limit', min: 1, max: MAX_UPLOAD_BYTES },
]

export const SETTINGS_FIELD_PATHS: Record<keyof SettingsForm, string> = {
  appName: 'meta.appName',
  appURL: 'meta.appURL',
  allowedOrigins: 'cors.allowedOrigins',
  allowCredentials: 'cors.allowCredentials',
  maxBodyBytes: 'limits.maxBodyBytes',
  maxUploadBodyBytes: 'limits.maxUploadBodyBytes',
  logsEnabled: 'logs.enabled',
  retentionDays: 'logs.retentionDays',
  tokenTTLSeconds: 'auth.tokenTTLSeconds',
  cooldownSeconds: 'auth.cooldownSeconds',
  rateLimitPerMinute: 'auth.rateLimitPerMinute',
  maxChallengeAttempts: 'auth.maxChallengeAttempts',
  batchEnabled: 'batch.enabled',
  batchMaxRequests: 'batch.maxRequests',
  batchTimeout: 'batch.timeout',
  batchMaxBodySize: 'batch.maxBodySize',
}

export function settingsToForm(settings: Settings): SettingsForm {
  return {
    appName: settings.meta.appName,
    appURL: settings.meta.appURL,
    allowedOrigins: settings.cors.allowedOrigins.join('\n'),
    allowCredentials: settings.cors.allowCredentials,
    maxBodyBytes: String(settings.limits.maxBodyBytes),
    maxUploadBodyBytes: String(settings.limits.maxUploadBodyBytes),
    logsEnabled: settings.logs.enabled,
    retentionDays: String(settings.logs.retentionDays),
    tokenTTLSeconds: String(settings.auth.tokenTTLSeconds),
    cooldownSeconds: String(settings.auth.cooldownSeconds),
    rateLimitPerMinute: String(settings.auth.rateLimitPerMinute),
    maxChallengeAttempts: String(settings.auth.maxChallengeAttempts),
    batchEnabled: settings.batch.enabled,
    batchMaxRequests: String(settings.batch.maxRequests),
    batchTimeout: String(settings.batch.timeout),
    batchMaxBodySize: String(settings.batch.maxBodySize),
  }
}

export function parseOrigins(raw: string): string[] {
  const origins: string[] = []
  for (const line of raw.split(/[\n,]/)) {
    const value = line.trim()
    if (value !== '' && !origins.includes(value)) {
      origins.push(value)
    }
  }
  return origins
}

function parseWholeNumber(raw: string): number | null {
  const value = raw.trim()
  if (!/^\d+$/.test(value)) {
    return null
  }
  const parsed = Number(value)
  return Number.isSafeInteger(parsed) ? parsed : null
}

function validateOrigin(origin: string): string {
  if (origin === '*') {
    return ''
  }
  let parsed: URL
  try {
    parsed = new URL(origin)
  } catch {
    return `"${origin}" must be scheme://host[:port].`
  }
  const hasExtras = parsed.pathname !== '/' || parsed.search !== '' || parsed.hash !== ''
  if (
    (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') ||
    hasExtras ||
    parsed.username !== ''
  ) {
    return `"${origin}" must be scheme://host[:port].`
  }
  return ''
}

function validateAppURL(raw: string): string {
  let parsed: URL
  try {
    parsed = new URL(raw.trim())
  } catch {
    return 'Enter an absolute http(s) URL.'
  }
  const invalid =
    (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') ||
    parsed.username !== '' ||
    parsed.search !== '' ||
    parsed.hash !== ''
  return invalid ? 'Enter an absolute http(s) URL without query or fragment.' : ''
}

export function validateSettingsForm(form: SettingsForm): SettingsFormErrors {
  const errors: SettingsFormErrors = {}
  const name = form.appName.trim()
  if (name === '' || name.length > 128) {
    errors.appName = 'Enter a name up to 128 characters.'
  }
  const urlError = validateAppURL(form.appURL)
  if (urlError !== '') {
    errors.appURL = urlError
  }
  const origins = parseOrigins(form.allowedOrigins)
  if (origins.length > 100) {
    errors.allowedOrigins = 'Use at most 100 origins.'
  } else {
    for (const origin of origins) {
      const originError = validateOrigin(origin)
      if (originError !== '') {
        errors.allowedOrigins = originError
        break
      }
    }
  }
  if (!errors.allowedOrigins && origins.includes('*') && form.allowCredentials) {
    errors.allowCredentials = 'Wildcard origin cannot be combined with credentials.'
  }
  for (const rule of NUMERIC_RULES) {
    const parsed = parseWholeNumber(String(form[rule.key]))
    if (parsed === null || parsed < rule.min || parsed > rule.max) {
      errors[rule.key] = `${rule.label} must be a whole number between ${rule.min} and ${rule.max}.`
    }
  }
  return errors
}

function setPatch(patch: SettingsPatch, path: string, value: unknown): void {
  const [group, key] = path.split('.')
  patch[group] = { ...patch[group], [key]: value }
}

export function buildSettingsPatch(original: Settings, form: SettingsForm): SettingsPatch {
  const patch: SettingsPatch = {}
  const next = settingsToForm(original)
  const origins = parseOrigins(form.allowedOrigins)
  const originalOrigins = parseOrigins(next.allowedOrigins)
  const originsChanged = origins.join('\n') !== originalOrigins.join('\n')
  const entries: Array<[keyof SettingsForm, unknown]> = [
    ['appName', form.appName.trim()],
    ['appURL', form.appURL.trim()],
    ['allowCredentials', form.allowCredentials],
    ['logsEnabled', form.logsEnabled],
    ['batchEnabled', form.batchEnabled],
  ]
  for (const rule of NUMERIC_RULES) {
    entries.push([rule.key, parseWholeNumber(String(form[rule.key]))])
  }
  if (originsChanged) {
    entries.push(['allowedOrigins', origins])
  }
  for (const [key, value] of entries) {
    const previous = String(next[key])
    const before = key === 'allowedOrigins' ? '' : previous.trim()
    const after = typeof value === 'string' ? value : String(value)
    if (key === 'allowedOrigins' || before !== after) {
      setPatch(patch, SETTINGS_FIELD_PATHS[key], value)
    }
  }
  return patch
}

export function isPatchEmpty(patch: SettingsPatch): boolean {
  return Object.keys(patch).length === 0
}

export function serverErrorsToForm(error: ApiError): SettingsFormErrors {
  const errors: SettingsFormErrors = {}
  const messages = fieldErrors(error)
  const byPath: Record<string, keyof SettingsForm> = {}
  for (const [field, path] of Object.entries(SETTINGS_FIELD_PATHS)) {
    byPath[path] = field as keyof SettingsForm
  }
  for (const [path, message] of Object.entries(messages)) {
    const target = byPath[path] ?? byPath[path.replace(/\.\d+$/, '')]
    if (target) {
      errors[target] = message
    }
  }
  return errors
}
