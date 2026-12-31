<script setup lang="ts">
import { useMfaChallenge } from '../composables/useMfaChallenge'

const props = defineProps<{
  mfaId: string
  email: string
}>()

const emit = defineEmits<{
  verified: []
  cancel: []
}>()

const {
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
} = useMfaChallenge(props.mfaId, props.email, () => emit('verified'))
</script>

<template>
  <div>
    <h1 id="login-title" class="title">Two-factor authentication</h1>
    <p class="subtitle">Complete the second step for {{ email }}.</p>

    <p v-if="loadingMethods" class="hint" aria-busy="true">Checking verification methods…</p>

    <div v-else-if="methodsError" class="form">
      <div class="alert" role="alert">{{ methodsError }}</div>
      <button type="button" class="btn-secondary" @click="emit('cancel')">Back to sign in</button>
    </div>

    <form v-else class="form" novalidate @submit.prevent="submit">
      <div v-if="error" class="alert" role="alert">{{ error }}</div>

      <fieldset v-if="available.otp && available.totp" class="methods">
        <legend>Verification method</legend>
        <label class="method-option">
          <input
            type="radio"
            name="mfa-method"
            value="totp"
            :checked="method === 'totp'"
            @change="choose('totp')"
          />
          Authenticator app
        </label>
        <label class="method-option">
          <input
            type="radio"
            name="mfa-method"
            value="otp"
            :checked="method === 'otp'"
            @change="choose('otp')"
          />
          Email code
        </label>
      </fieldset>

      <template v-if="method === 'totp'">
        <div class="field">
          <label for="totp-code">Authenticator code</label>
          <input
            id="totp-code"
            v-model="code"
            name="totp-code"
            inputmode="numeric"
            autocomplete="one-time-code"
            :aria-invalid="Boolean(codeError)"
            :aria-describedby="codeError ? 'totp-code-error' : undefined"
          />
          <p v-if="codeError" id="totp-code-error" class="field-error">{{ codeError }}</p>
        </div>
        <button class="btn-primary" type="submit" :disabled="verifying">
          {{ verifying ? 'Verifying…' : 'Verify code' }}
        </button>
      </template>

      <template v-else>
        <p v-if="info" class="hint" role="status">{{ info }}</p>
        <button
          v-if="!otpId"
          type="button"
          class="btn-secondary"
          :disabled="sending"
          @click="sendOTP"
        >
          {{ sending ? 'Sending…' : 'Send email code' }}
        </button>
        <template v-else>
          <div class="field">
            <label for="otp-code">Email code</label>
            <input
              id="otp-code"
              v-model="code"
              name="otp-code"
              inputmode="numeric"
              autocomplete="one-time-code"
              :aria-invalid="Boolean(codeError)"
              :aria-describedby="codeError ? 'otp-code-error' : undefined"
            />
            <p v-if="codeError" id="otp-code-error" class="field-error">{{ codeError }}</p>
          </div>
          <button class="btn-primary" type="submit" :disabled="verifying">
            {{ verifying ? 'Verifying…' : 'Verify code' }}
          </button>
          <button
            type="button"
            class="btn-secondary"
            :disabled="sending || verifying"
            @click="sendOTP"
          >
            {{ sending ? 'Sending…' : 'Resend email code' }}
          </button>
        </template>
      </template>

      <button type="button" class="btn-link" @click="emit('cancel')">Back to sign in</button>
    </form>
  </div>
</template>

<style scoped>
.methods {
  border: 0;
  padding: 0;
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.methods legend {
  font-size: 14px;
  font-weight: 500;
  padding: 0;
  margin-bottom: 2px;
}

.method-option {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 14px;
  cursor: pointer;
}

.method-option input {
  accent-color: var(--accent);
}
</style>
