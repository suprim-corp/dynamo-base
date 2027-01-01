<script setup lang="ts">
import type { SettingsForm, SettingsFormErrors } from '../../lib/settings_form'

defineProps<{
  form: SettingsForm
  errors: SettingsFormErrors
}>()
</script>

<template>
  <section class="form-section" aria-labelledby="settings-limits">
    <h2 id="settings-limits" class="section-heading">Request limits</h2>
    <p class="section-hint">Maximum request body sizes in bytes.</p>
    <div class="option-grid">
      <div class="option-field">
        <label for="set-body">JSON body limit</label>
        <input
          id="set-body"
          v-model="form.maxBodyBytes"
          type="text"
          inputmode="numeric"
          :aria-invalid="Boolean(errors.maxBodyBytes)"
        />
        <p v-if="errors.maxBodyBytes" class="field-error" role="alert">
          {{ errors.maxBodyBytes }}
        </p>
      </div>
      <div class="option-field">
        <label for="set-upload">Upload body limit</label>
        <input
          id="set-upload"
          v-model="form.maxUploadBodyBytes"
          type="text"
          inputmode="numeric"
          :aria-invalid="Boolean(errors.maxUploadBodyBytes)"
        />
        <p v-if="errors.maxUploadBodyBytes" class="field-error" role="alert">
          {{ errors.maxUploadBodyBytes }}
        </p>
      </div>
    </div>
  </section>

  <section class="form-section" aria-labelledby="settings-logs">
    <h2 id="settings-logs" class="section-heading">Logs</h2>
    <p class="section-hint">Structured operational logs stored in DynamoDB with a TTL.</p>
    <div class="option-checks">
      <label class="option-check">
        <input v-model="form.logsEnabled" type="checkbox" />
        Store logs
      </label>
    </div>
    <div class="option-field">
      <label for="set-retention">Retention (days)</label>
      <input
        id="set-retention"
        v-model="form.retentionDays"
        type="text"
        inputmode="numeric"
        :aria-invalid="Boolean(errors.retentionDays)"
      />
      <p v-if="errors.retentionDays" class="field-error" role="alert">
        {{ errors.retentionDays }}
      </p>
    </div>
  </section>
</template>
