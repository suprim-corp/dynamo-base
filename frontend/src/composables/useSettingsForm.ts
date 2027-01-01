import { computed, reactive, ref } from 'vue'
import { ApiError } from '../lib/api'
import { getSettings, patchSettings, type Settings } from '../lib/settings'
import {
  buildSettingsPatch,
  isPatchEmpty,
  serverErrorsToForm,
  settingsToForm,
  validateSettingsForm,
  type SettingsForm,
  type SettingsFormErrors,
} from '../lib/settings_form'

function emptyForm(): SettingsForm {
  return {
    appName: '',
    appURL: '',
    allowedOrigins: '',
    allowCredentials: false,
    maxBodyBytes: '',
    maxUploadBodyBytes: '',
    logsEnabled: true,
    retentionDays: '',
    tokenTTLSeconds: '',
    cooldownSeconds: '',
    rateLimitPerMinute: '',
    maxChallengeAttempts: '',
    batchEnabled: false,
    batchMaxRequests: '',
    batchTimeout: '',
    batchMaxBodySize: '',
  }
}

export function useSettingsForm() {
  const form = reactive<SettingsForm>(emptyForm())
  const settings = ref<Settings | null>(null)
  const loading = ref(true)
  const saving = ref(false)
  const loadError = ref('')
  const saveError = ref('')
  const savedMessage = ref('')
  const errors = ref<SettingsFormErrors>({})
  const baseline = ref('')
  let loadSequence = 0

  function snapshot(): string {
    return JSON.stringify(form)
  }

  const isDirty = computed(() => settings.value !== null && snapshot() !== baseline.value)

  function apply(next: Settings): void {
    settings.value = next
    Object.assign(form, settingsToForm(next))
    baseline.value = snapshot()
  }

  async function load(): Promise<void> {
    loadSequence += 1
    const current = loadSequence
    loading.value = true
    loadError.value = ''
    try {
      const next = await getSettings()
      if (current === loadSequence) {
        apply(next)
      }
    } catch (error) {
      if (current === loadSequence) {
        loadError.value =
          error instanceof ApiError ? error.message : 'Settings could not be loaded.'
      }
    } finally {
      if (current === loadSequence) {
        loading.value = false
      }
    }
  }

  function reset(): void {
    if (settings.value) {
      apply(settings.value)
    }
    errors.value = {}
    saveError.value = ''
    savedMessage.value = ''
  }

  async function save(): Promise<boolean> {
    const original = settings.value
    if (!original || saving.value) {
      return false
    }
    saveError.value = ''
    savedMessage.value = ''
    const found = validateSettingsForm(form)
    errors.value = found
    if (Object.keys(found).length > 0) {
      return false
    }
    const patch = buildSettingsPatch(original, form)
    if (isPatchEmpty(patch)) {
      savedMessage.value = 'No changes to save.'
      return true
    }
    saving.value = true
    try {
      const next = await patchSettings(patch)
      apply(next)
      savedMessage.value = 'Settings saved.'
      return true
    } catch (error) {
      if (error instanceof ApiError) {
        errors.value = serverErrorsToForm(error)
        saveError.value = error.message
      } else {
        saveError.value = 'Settings could not be saved.'
      }
      return false
    } finally {
      saving.value = false
    }
  }

  return {
    form,
    settings,
    loading,
    saving,
    loadError,
    saveError,
    savedMessage,
    errors,
    isDirty,
    load,
    reset,
    save,
  }
}
