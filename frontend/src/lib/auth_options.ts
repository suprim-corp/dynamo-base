export interface OAuth2ProviderState {
  name: string
  displayName: string
  clientId: string
  clientSecretEnv: string
  authURL: string
  tokenURL: string
  userInfoURL: string
  scopes: string
  // The server distinguishes three states: scopes absent (use preset defaults), an
  // explicit empty list (send no scope) and an explicit list. Blank text alone cannot
  // tell the first two apart, so the empty-list state is tracked separately.
  noScopes: boolean
  // True when the stored provider carried explicit scopes. Clearing them then sends
  // null so the server falls back to its defaults instead of an empty override.
  hadScopes: boolean
  pkce: boolean
}

export interface AuthOptionsState {
  passwordEnabled: boolean
  identityFields: string
  otpEnabled: boolean
  otpDuration: string
  otpLength: string
  mfaEnabled: boolean
  mfaDuration: string
  mfaRule: string
  oauth2Enabled: boolean
  providers: OAuth2ProviderState[]
}

const SUPERUSERS_COLLECTION = '_superusers'

// The server forces OAuth2 off for the superusers collection.
export function supportsOAuth2(collectionName: string): boolean {
  return collectionName.trim() !== SUPERUSERS_COLLECTION
}

export const DEFAULT_OTP_DURATION = 180
export const DEFAULT_OTP_LENGTH = 8
export const DEFAULT_MFA_DURATION = 600

function asRecord(value: unknown): Record<string, unknown> {
  if (value && typeof value === 'object' && !Array.isArray(value)) {
    return value as Record<string, unknown>
  }
  return {}
}

function asString(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function asNumberText(value: unknown, fallback: number): string {
  return typeof value === 'number' && Number.isFinite(value) ? String(value) : String(fallback)
}

function stringList(value: unknown): string[] {
  if (!Array.isArray(value)) {
    return []
  }
  return value.filter((item): item is string => typeof item === 'string')
}

export function splitWords(raw: string): string[] {
  const words: string[] = []
  for (const part of raw.split(/[\s,]+/)) {
    if (part !== '' && !words.includes(part)) {
      words.push(part)
    }
  }
  return words
}

export function emptyProvider(): OAuth2ProviderState {
  return {
    name: '',
    displayName: '',
    clientId: '',
    clientSecretEnv: '',
    authURL: '',
    tokenURL: '',
    userInfoURL: '',
    scopes: '',
    noScopes: false,
    hadScopes: false,
    pkce: true,
  }
}

export function emptyAuthOptions(): AuthOptionsState {
  return {
    passwordEnabled: true,
    identityFields: 'email',
    otpEnabled: false,
    otpDuration: String(DEFAULT_OTP_DURATION),
    otpLength: String(DEFAULT_OTP_LENGTH),
    mfaEnabled: false,
    mfaDuration: String(DEFAULT_MFA_DURATION),
    mfaRule: '',
    oauth2Enabled: false,
    providers: [],
  }
}

function providerFromRaw(raw: unknown): OAuth2ProviderState {
  const provider = asRecord(raw)
  const scopes = stringList(provider.scopes)
  const storedExplicitly = Array.isArray(provider.scopes)
  return {
    name: asString(provider.name),
    displayName: asString(provider.displayName),
    clientId: asString(provider.clientId),
    clientSecretEnv: asString(provider.clientSecretEnv),
    authURL: asString(provider.authURL),
    tokenURL: asString(provider.tokenURL),
    userInfoURL: asString(provider.userInfoURL),
    scopes: scopes.join(' '),
    noScopes: storedExplicitly && scopes.length === 0,
    hadScopes: storedExplicitly,
    pkce: provider.pkce !== false,
  }
}

export function authOptionsFromCollection(collection: Record<string, unknown>): AuthOptionsState {
  const password = asRecord(collection.passwordAuth)
  const otp = asRecord(collection.otp)
  const mfa = asRecord(collection.mfa)
  const oauth2 = asRecord(collection.oauth2)
  const identity = stringList(password.identityFields)
  const providers = Array.isArray(oauth2.providers) ? oauth2.providers : []
  return {
    passwordEnabled: password.enabled !== false,
    identityFields: identity.length > 0 ? identity.join(', ') : 'email',
    otpEnabled: otp.enabled === true,
    otpDuration: asNumberText(otp.duration, DEFAULT_OTP_DURATION),
    otpLength: asNumberText(otp.length, DEFAULT_OTP_LENGTH),
    mfaEnabled: mfa.enabled === true,
    mfaDuration: asNumberText(mfa.duration, DEFAULT_MFA_DURATION),
    mfaRule: asString(mfa.rule),
    oauth2Enabled: oauth2.enabled === true,
    providers: providers.map(providerFromRaw),
  }
}
