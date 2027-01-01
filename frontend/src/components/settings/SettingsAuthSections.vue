<script setup lang="ts">
import type { Settings } from '../../lib/settings'
import type { SettingsForm, SettingsFormErrors } from '../../lib/settings_form'

defineProps<{
  form: SettingsForm
  errors: SettingsFormErrors
  settings: Settings | null
}>()

function status(configured: boolean): string {
  return configured ? 'Configured' : 'Not configured'
}
</script>

<template>
  <section class="form-section" aria-labelledby="settings-auth">
    <h2 id="settings-auth" class="section-heading">Authentication</h2>
    <p class="section-hint">Token lifetime and abuse protection for auth endpoints.</p>
    <div class="option-grid">
      <div class="option-field">
        <label for="set-ttl">Token lifetime (seconds)</label>
        <input
          id="set-ttl"
          v-model="form.tokenTTLSeconds"
          type="text"
          inputmode="numeric"
          :aria-invalid="Boolean(errors.tokenTTLSeconds)"
        />
        <p v-if="errors.tokenTTLSeconds" class="field-error" role="alert">
          {{ errors.tokenTTLSeconds }}
        </p>
      </div>
      <div class="option-field">
        <label for="set-cooldown">Request cooldown (seconds)</label>
        <input
          id="set-cooldown"
          v-model="form.cooldownSeconds"
          type="text"
          inputmode="numeric"
          :aria-invalid="Boolean(errors.cooldownSeconds)"
        />
        <p v-if="errors.cooldownSeconds" class="field-error" role="alert">
          {{ errors.cooldownSeconds }}
        </p>
      </div>
      <div class="option-field">
        <label for="set-rate">Requests per minute</label>
        <input
          id="set-rate"
          v-model="form.rateLimitPerMinute"
          type="text"
          inputmode="numeric"
          :aria-invalid="Boolean(errors.rateLimitPerMinute)"
        />
        <p v-if="errors.rateLimitPerMinute" class="field-error" role="alert">
          {{ errors.rateLimitPerMinute }}
        </p>
      </div>
      <div class="option-field">
        <label for="set-attempts">Challenge attempts</label>
        <input
          id="set-attempts"
          v-model="form.maxChallengeAttempts"
          type="text"
          inputmode="numeric"
          :aria-invalid="Boolean(errors.maxChallengeAttempts)"
        />
        <p v-if="errors.maxChallengeAttempts" class="field-error" role="alert">
          {{ errors.maxChallengeAttempts }}
        </p>
      </div>
    </div>
  </section>

  <section v-if="settings" class="form-section" aria-labelledby="settings-services">
    <h2 id="settings-services" class="section-heading">Integrations</h2>
    <p class="section-hint">Read-only. Configure these with environment variables.</p>
    <ul class="service-list">
      <li>
        Mail delivery
        <span class="badge">{{ status(settings.services.mailConfigured) }}</span>
      </li>
      <li>
        File storage
        <span class="badge">{{ status(settings.services.fileStorageConfigured) }}</span>
      </li>
      <li>
        OTP sign-in
        <span class="badge">{{ status(settings.services.otpConfigured) }}</span>
      </li>
      <li>
        TOTP MFA
        <span class="badge">{{ status(settings.services.totpConfigured) }}</span>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.service-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 10px;
}

.service-list li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
</style>
