import { apiRequest } from './api'

interface SettingsBrand {
  meta?: {
    appName?: string
  }
}

export async function fetchAppName(): Promise<string> {
  try {
    const settings = await apiRequest<SettingsBrand>('/settings')
    if (typeof settings.meta?.appName === 'string' && settings.meta.appName !== '') {
      return settings.meta.appName
    }
  } catch {
    return 'DynamoBase'
  }
  return 'DynamoBase'
}
