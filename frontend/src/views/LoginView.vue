<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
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

async function submit(): Promise<void> {
  fieldErrorsState.identity = form.identity.trim() ? undefined : 'Enter your email address.'
  fieldErrorsState.password = form.password ? undefined : 'Enter your password.'
  formError.value = ''
  if (fieldErrorsState.identity || fieldErrorsState.password) {
    return
  }

  submitting.value = true
  try {
    await login(form.identity, form.password)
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
</script>

<template>
  <main class="login-page">
    <section class="login-card" aria-labelledby="login-title">
      <div class="brand">
        <span class="brand-mark" aria-hidden="true">DB</span>
        <span class="brand-text">DynamoBase</span>
      </div>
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

        <button class="submit" type="submit" :disabled="submitting">
          {{ submitting ? 'Signing in…' : 'Sign in' }}
        </button>
      </form>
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

.title {
  margin: 0;
  font-size: 22px;
  line-height: 1.3;
}

.subtitle {
  margin: 6px 0 24px;
  color: var(--muted);
  font-size: 14px;
}

.form {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.field label {
  font-size: 14px;
  font-weight: 500;
}

.field input {
  width: 100%;
  padding: 10px 12px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--bg);
  color: var(--text);
}

.field input:focus {
  border-color: var(--accent);
}

.field input[aria-invalid='true'] {
  border-color: var(--danger);
}

.field-error {
  margin: 0;
  color: var(--danger);
  font-size: 13px;
}

.alert {
  padding: 10px 12px;
  border: 1px solid var(--danger-border);
  background: var(--danger-bg);
  color: var(--danger);
  border-radius: 8px;
  font-size: 14px;
}

.submit {
  width: 100%;
  padding: 10px 14px;
  border: 0;
  border-radius: 8px;
  background: var(--accent);
  color: var(--accent-contrast);
  font-weight: 600;
  cursor: pointer;
}

.submit:hover:not(:disabled) {
  background: var(--accent-hover);
}

.submit:disabled {
  opacity: 0.65;
  cursor: not-allowed;
}

@media (max-width: 420px) {
  .login-card {
    padding: 24px 20px;
  }
}
</style>
