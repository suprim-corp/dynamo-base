import { apiRequest } from './api'

export interface SettingsMeta {
  appName: string
  appURL: string
}

export interface SettingsCors {
  allowedOrigins: string[]
  allowCredentials: boolean
}

export interface SettingsLimits {
  maxBodyBytes: number
  maxUploadBodyBytes: number
}

export interface SettingsLogs {
  enabled: boolean
  retentionDays: number
}

export interface SettingsAuth {
  tokenTTLSeconds: number
  cooldownSeconds: number
  rateLimitPerMinute: number
  maxChallengeAttempts: number
}

export interface SettingsBatch {
  enabled: boolean
  maxRequests: number
  timeout: number
  maxBodySize: number
}

export interface SettingsServices {
  mailConfigured: boolean
  fileStorageConfigured: boolean
  otpConfigured: boolean
  totpConfigured: boolean
}

export interface Settings {
  meta: SettingsMeta
  cors: SettingsCors
  limits: SettingsLimits
  logs: SettingsLogs
  auth: SettingsAuth
  batch: SettingsBatch
  services: SettingsServices
}

export type SettingsPatch = Record<string, Record<string, unknown>>

export function getSettings(): Promise<Settings> {
  return apiRequest<Settings>('/settings')
}

export function patchSettings(patch: SettingsPatch): Promise<Settings> {
  return apiRequest<Settings>('/settings', { method: 'PATCH', body: patch })
}
