<script setup lang="ts">
import type { SettingsForm, SettingsFormErrors } from '../../lib/settings_form'

defineProps<{
  form: SettingsForm
  errors: SettingsFormErrors
}>()
</script>

<template>
  <section class="form-section" aria-labelledby="settings-meta">
    <h2 id="settings-meta" class="section-heading">Application</h2>
    <p class="section-hint">Name and public URL used in emails and the admin header.</p>
    <div class="option-grid">
      <div class="option-field">
        <label for="set-app-name">Application name</label>
        <input
          id="set-app-name"
          v-model="form.appName"
          type="text"
          autocomplete="off"
          :aria-invalid="Boolean(errors.appName)"
        />
        <p v-if="errors.appName" class="field-error" role="alert">{{ errors.appName }}</p>
      </div>
      <div class="option-field">
        <label for="set-app-url">Application URL</label>
        <input
          id="set-app-url"
          v-model="form.appURL"
          type="url"
          autocomplete="off"
          spellcheck="false"
          :aria-invalid="Boolean(errors.appURL)"
        />
        <p v-if="errors.appURL" class="field-error" role="alert">{{ errors.appURL }}</p>
      </div>
    </div>
  </section>

  <section class="form-section" aria-labelledby="settings-cors">
    <h2 id="settings-cors" class="section-heading">CORS</h2>
    <p class="section-hint">One origin per line, for example https://app.example.com.</p>
    <div class="option-field">
      <label for="set-origins">Allowed origins</label>
      <textarea
        id="set-origins"
        v-model="form.allowedOrigins"
        rows="4"
        spellcheck="false"
        :aria-invalid="Boolean(errors.allowedOrigins)"
      ></textarea>
      <p v-if="errors.allowedOrigins" class="field-error" role="alert">
        {{ errors.allowedOrigins }}
      </p>
    </div>
    <div class="option-checks">
      <label class="option-check">
        <input v-model="form.allowCredentials" type="checkbox" />
        Allow credentials
      </label>
    </div>
    <p v-if="errors.allowCredentials" class="field-error" role="alert">
      {{ errors.allowCredentials }}
    </p>
  </section>
</template>
