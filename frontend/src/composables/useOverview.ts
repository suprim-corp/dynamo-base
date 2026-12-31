import { computed, onMounted, ref } from 'vue'
import { apiRequest, ApiError } from '../lib/api'
import { authState } from '../lib/auth'

interface HealthResponse {
  code: number
  message: string
  data: Record<string, unknown>
}

interface SettingsResponse {
  meta: {
    appName: string
    appURL: string
  }
  services: {
    mailConfigured: boolean
    fileStorageConfigured: boolean
    otpConfigured: boolean
    totpConfigured: boolean
  }
}

interface CollectionsResponse {
  totalItems: number
  items: unknown[]
}

export interface ServiceStatus {
  label: string
  enabled: boolean
}

export function useOverview() {
  const loading = ref(true)
  const error = ref('')
  const healthOk = ref(false)
  const healthMessage = ref('')
  const settings = ref<SettingsResponse | null>(null)
  const collectionCount = ref<number | null>(null)

  const appName = computed(() => settings.value?.meta.appName ?? 'DynamoBase')
  const signedInAs = computed(() => authState.record?.email ?? 'Unknown superuser')

  const services = computed<ServiceStatus[]>(() => {
    const value = settings.value?.services
    if (!value) {
      return []
    }
    return [
      { label: 'Mail delivery', enabled: value.mailConfigured },
      { label: 'File storage', enabled: value.fileStorageConfigured },
      { label: 'OTP sign-in', enabled: value.otpConfigured },
      { label: 'TOTP MFA', enabled: value.totpConfigured },
    ]
  })

  async function load(): Promise<void> {
    loading.value = true
    error.value = ''

    const [healthResult, settingsResult, collectionsResult] = await Promise.allSettled([
      apiRequest<HealthResponse>('/health'),
      apiRequest<SettingsResponse>('/settings'),
      apiRequest<CollectionsResponse>('/collections', {
        query: { perPage: 1, fields: 'id' },
      }),
    ])

    healthOk.value = healthResult.status === 'fulfilled' && healthResult.value.code === 200
    healthMessage.value =
      healthResult.status === 'fulfilled' ? healthResult.value.message : 'Health check failed.'
    settings.value = settingsResult.status === 'fulfilled' ? settingsResult.value : null
    collectionCount.value =
      collectionsResult.status === 'fulfilled' ? collectionsResult.value.totalItems : null

    const failures = [healthResult, settingsResult, collectionsResult].filter(
      (result): result is PromiseRejectedResult => result.status === 'rejected',
    )
    if (failures.length > 0) {
      const reason: unknown = failures[0].reason
      error.value =
        reason instanceof ApiError
          ? reason.message
          : 'Some overview data could not be loaded. Retry the request.'
    }
    loading.value = false
  }

  onMounted(() => {
    void load()
  })

  return {
    loading,
    error,
    healthOk,
    healthMessage,
    settings,
    collectionCount,
    appName,
    signedInAs,
    services,
    load,
  }
}
