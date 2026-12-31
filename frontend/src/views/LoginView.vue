<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import MfaChallenge from '../components/MfaChallenge.vue'
import { ApiError, fieldErrors } from '../lib/api'
import { login } from '../lib/auth'
import { safeRedirect } from '../lib/redirect'

const router = useRouter()
const route = useRoute()

const form = reactive({
  identity: '',
  password: '',
})
const fieldErrorsState = reactive<{ identity?: string; password?: string }>({})
const formError = ref('')
const submitting = ref(false)
const mfa = ref<{ mfaId: string } | null>(null)

async function submit(): Promise<void> {
  fieldErrorsState.identity = form.identity.trim() ? undefined : 'Enter your email address.'
  fieldErrorsState.password = form.password ? undefined : 'Enter your password.'
  formError.value = ''
  if (fieldErrorsState.identity || fieldErrorsState.password) {
    return
  }

  submitting.value = true
  try {
    const result = await login(form.identity, form.password)
    if (result.status === 'mfa') {
      mfa.value = { mfaId: result.mfaId }
      return
    }
    await router.replace(safeRedirect(route.query.redirect))
  } catch (error) {
    if (error instanceof ApiError) {
      const fields = fieldErrors(error)
      fieldErrorsState.identity = fields.identity
      fieldErrorsState.password = fields.password
      if (!fieldErrorsState.identity && !fieldErrorsState.password) {
        formError.value = error.message
      }
    } else if (error instanceof Error && error.message) {
      formError.value = error.message
    } else {
      formError.value = 'Sign in failed. Try again.'
    }
  } finally {
    submitting.value = false
  }
}

async function completeMfa(): Promise<void> {
  await router.replace(safeRedirect(route.query.redirect))
}

function cancelMfa(): void {
  mfa.value = null
  form.password = ''
}
</script>

<template>
  <main class="login-page">
    <section class="login-card" aria-labelledby="login-title">
      <div class="brand">
        <span class="brand-mark" aria-hidden="true">DB</span>
        <span class="brand-text">DynamoBase</span>
      </div>

      <MfaChallenge
        v-if="mfa"
        :mfa-id="mfa.mfaId"
        :email="form.identity.trim()"
        @verified="completeMfa"
        @cancel="cancelMfa"
      />

      <template v-else>
        <h1 id="login-title" class="title">Sign in to the admin</h1>
        <p class="subtitle">Use your superuser email and password.</p>

        <form class="form" novalidate @submit.prevent="submit">
          <div v-if="formError" class="alert" role="alert">{{ formError }}</div>

          <div class="field">
            <label for="identity">Email address</label>
            <input
              id="identity"
              v-model="form.identity"
              name="identity"
              type="email"
              autocomplete="username"
              autocapitalize="none"
              spellcheck="false"
              :aria-invalid="Boolean(fieldErrorsState.identity)"
              :aria-describedby="fieldErrorsState.identity ? 'identity-error' : undefined"
            />
            <p v-if="fieldErrorsState.identity" id="identity-error" class="field-error">
              {{ fieldErrorsState.identity }}
            </p>
          </div>

          <div class="field">
            <label for="password">Password</label>
            <input
              id="password"
              v-model="form.password"
              name="password"
              type="password"
              autocomplete="current-password"
              :aria-invalid="Boolean(fieldErrorsState.password)"
              :aria-describedby="fieldErrorsState.password ? 'password-error' : undefined"
            />
            <p v-if="fieldErrorsState.password" id="password-error" class="field-error">
              {{ fieldErrorsState.password }}
            </p>
          </div>

          <button class="btn-primary" type="submit" :disabled="submitting">
            {{ submitting ? 'Signing in…' : 'Sign in' }}
          </button>
        </form>
      </template>
    </section>
  </main>
</template>

<style scoped>
.login-page {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 24px;
}

.login-card {
  width: 100%;
  max-width: 400px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 14px;
  box-shadow: var(--shadow);
  padding: 32px;
}

.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 20px;
}

.brand-mark {
  width: 32px;
  height: 32px;
  border-radius: 8px;
  background: var(--accent);
  color: var(--accent-contrast);
  display: inline-grid;
  place-items: center;
  font-size: 12px;
  font-weight: 700;
}

.brand-text {
  font-weight: 600;
}

@media (max-width: 420px) {
  .login-card {
    padding: 24px 20px;
  }
}
</style>
