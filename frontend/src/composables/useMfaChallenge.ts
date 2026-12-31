import { onMounted, reactive, ref } from 'vue'
import { ApiError, apiRequest, fieldErrors } from '../lib/api'
import { completeMFAWithOTP, completeMFAWithTOTP, requestLoginOTP } from '../lib/auth_mfa'

type Method = 'otp' | 'totp'

interface MethodsResponse {
  otp?: { enabled?: boolean }
  totp?: { enabled?: boolean }
}

export function useMfaChallenge(mfaId: string, email: string, onVerified: () => void) {
  const loadingMethods = ref(true)
  const methodsError = ref('')
  const available = reactive({ otp: false, totp: false })
  const method = ref<Method>('totp')
  const otpId = ref('')
  const sending = ref(false)
  const verifying = ref(false)
  const code = ref('')
  const error = ref('')
  const codeError = ref('')
  const info = ref('')

  onMounted(async () => {
    try {
      const res = await apiRequest<MethodsResponse>(
        '/collections/_superusers/auth-methods',
        { skipAuth: true, skipUnauthorizedHandler: true },
      )
      available.otp = Boolean(res.otp?.enabled)
      available.totp = Boolean(res.totp?.enabled)
      if (available.totp) {
        method.value = 'totp'
      } else if (available.otp) {
        method.value = 'otp'
      }
      if (!available.otp && !available.totp) {
        methodsError.value = 'No second factor is configured for superuser accounts.'
      }
    } catch {
      // The challenge is still valid; let the verification endpoint report
      // which method is unavailable.
      available.otp = true
      available.totp = true
      method.value = 'totp'
    } finally {
      loadingMethods.value = false
    }
  })

  function choose(next: Method): void {
    method.value = next
    code.value = ''
    otpId.value = ''
    error.value = ''
    codeError.value = ''
    info.value = ''
  }

  function applyError(err: unknown): void {
    if (err instanceof ApiError) {
      const fields = fieldErrors(err)
      codeError.value = fields.code ?? fields.password ?? ''
      if (!codeError.value) {
        error.value = err.message
      }
      return
    }
    error.value = 'Verification failed. Try again.'
  }

  async function sendOTP(): Promise<void> {
    if (sending.value) {
      return
    }
    sending.value = true
    error.value = ''
    codeError.value = ''
    try {
      otpId.value = await requestLoginOTP(email)
      code.value = ''
      info.value = `We sent a verification code to ${email}.`
    } catch (err) {
      applyError(err)
    } finally {
      sending.value = false
    }
  }

  async function verifyOTP(): Promise<void> {
    codeError.value = code.value.trim() ? '' : 'Enter the code from your email.'
    if (codeError.value) {
      return
    }
    verifying.value = true
    error.value = ''
    try {
      await completeMFAWithOTP(mfaId, otpId.value, code.value)
      onVerified()
    } catch (err) {
      applyError(err)
    } finally {
      verifying.value = false
    }
  }

  async function verifyTOTP(): Promise<void> {
    codeError.value = code.value.trim() ? '' : 'Enter the code from your authenticator app.'
    if (codeError.value) {
      return
    }
    verifying.value = true
    error.value = ''
    try {
      await completeMFAWithTOTP(mfaId, code.value)
      onVerified()
    } catch (err) {
      applyError(err)
    } finally {
      verifying.value = false
    }
  }

  async function submit(): Promise<void> {
    if (verifying.value || sending.value) {
      return
    }
    if (method.value === 'otp') {
      if (!otpId.value) {
        await sendOTP()
        return
      }
      await verifyOTP()
      return
    }
    await verifyTOTP()
  }

  return {
    loadingMethods,
    methodsError,
    available,
    method,
    otpId,
    sending,
    verifying,
    code,
    error,
    codeError,
    info,
    choose,
    sendOTP,
    submit,
  }
}
