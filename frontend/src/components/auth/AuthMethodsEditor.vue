<script setup lang="ts">
import { computed } from 'vue'
import { enabledMethodCount, type AuthOptionErrors } from '../../lib/auth_options_payload'
import type { AuthOptionsState } from '../../lib/auth_options'

const options = defineModel<AuthOptionsState>({ required: true })

defineProps<{
  errors: AuthOptionErrors
}>()

const methodCount = computed(() => enabledMethodCount(options.value))
</script>

<template>
  <div class="auth-methods">
    <fieldset class="auth-group">
      <legend>Password</legend>
      <label class="option-check">
        <input v-model="options.passwordEnabled" type="checkbox" />
        Allow sign-in with a password
      </label>
      <div v-if="options.passwordEnabled" class="option-field">
        <label for="auth-identity">Identity fields</label>
        <input
          id="auth-identity"
          v-model="options.identityFields"
          type="text"
          autocomplete="off"
          spellcheck="false"
          :aria-invalid="Boolean(errors['passwordAuth.identityFields'])"
        />
        <p class="option-hint">Comma or space separated field names, for example email, username.</p>
        <p v-if="errors['passwordAuth.identityFields']" class="field-error" role="alert">
          {{ errors['passwordAuth.identityFields'] }}
        </p>
      </div>
    </fieldset>

    <fieldset class="auth-group">
      <legend>One-time password (OTP)</legend>
      <label class="option-check">
        <input v-model="options.otpEnabled" type="checkbox" />
        Allow sign-in with an emailed code
      </label>
      <div v-if="options.otpEnabled" class="option-grid">
        <div class="option-field">
          <label for="auth-otp-duration">Code lifetime (seconds)</label>
          <input
            id="auth-otp-duration"
            v-model="options.otpDuration"
            type="text"
            inputmode="numeric"
            :aria-invalid="Boolean(errors['otp.duration'])"
          />
          <p v-if="errors['otp.duration']" class="field-error" role="alert">
            {{ errors['otp.duration'] }}
          </p>
        </div>
        <div class="option-field">
          <label for="auth-otp-length">Code length</label>
          <input
            id="auth-otp-length"
            v-model="options.otpLength"
            type="text"
            inputmode="numeric"
            :aria-invalid="Boolean(errors['otp.length'])"
          />
          <p v-if="errors['otp.length']" class="field-error" role="alert">
            {{ errors['otp.length'] }}
          </p>
        </div>
      </div>
    </fieldset>

    <fieldset class="auth-group">
      <legend>Multi-factor authentication (MFA)</legend>
      <label class="option-check">
        <input v-model="options.mfaEnabled" type="checkbox" />
        Require a second factor
      </label>
      <p class="option-hint">
        MFA needs at least two enabled methods. Currently enabled: {{ methodCount }}.
      </p>
      <p v-if="errors['mfa.enabled']" class="field-error" role="alert">
        {{ errors['mfa.enabled'] }}
      </p>
      <div v-if="options.mfaEnabled" class="option-grid">
        <div class="option-field">
          <label for="auth-mfa-duration">Challenge lifetime (seconds)</label>
          <input
            id="auth-mfa-duration"
            v-model="options.mfaDuration"
            type="text"
            inputmode="numeric"
            :aria-invalid="Boolean(errors['mfa.duration'])"
          />
          <p v-if="errors['mfa.duration']" class="field-error" role="alert">
            {{ errors['mfa.duration'] }}
          </p>
        </div>
        <div class="option-field">
          <label for="auth-mfa-rule">Apply when (filter, optional)</label>
          <input
            id="auth-mfa-rule"
            v-model="options.mfaRule"
            type="text"
            autocomplete="off"
            spellcheck="false"
            placeholder="verified = true"
            :aria-invalid="Boolean(errors['mfa.rule'])"
          />
          <p v-if="errors['mfa.rule']" class="field-error" role="alert">
            {{ errors['mfa.rule'] }}
          </p>
        </div>
      </div>
    </fieldset>
  </div>
</template>

<style scoped>
.auth-methods {
  display: grid;
  gap: 14px;
}

.auth-group {
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: 12px 14px 14px;
  display: grid;
  gap: 10px;
}

.auth-group legend {
  padding: 0 6px;
  font-size: 13px;
  font-weight: 600;
}
</style>
