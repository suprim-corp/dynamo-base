<script setup lang="ts">
import { emptyProvider, type AuthOptionsState } from '../../lib/auth_options'
import { oauth2Preset } from '../../lib/oauth2_presets'
import type { AuthOptionErrors } from '../../lib/auth_options_payload'

const options = defineModel<AuthOptionsState>({ required: true })

defineProps<{
  errors: AuthOptionErrors
}>()

function addProvider(): void {
  options.value.providers.push(emptyProvider())
}

function removeProvider(index: number): void {
  options.value.providers.splice(index, 1)
}

function err(errors: AuthOptionErrors, index: number, key: string): string {
  return errors[`oauth2.providers.${index}.${key}`] ?? ''
}

function presetScopes(name: string): string {
  const preset = oauth2Preset(name)
  return preset.scopes.join(' ')
}
</script>

<template>
  <fieldset class="auth-group">
    <legend>OAuth2 providers</legend>
    <label class="option-check">
      <input v-model="options.oauth2Enabled" type="checkbox" />
      Allow sign-in with an OAuth2 provider
    </label>
    <p class="option-hint">
      Client secrets are never stored here. Enter the name of the environment variable that holds
      each secret.
    </p>
    <p v-if="errors['oauth2.providers']" class="field-error" role="alert">
      {{ errors['oauth2.providers'] }}
    </p>

    <article
      v-for="(provider, index) in options.providers"
      :key="index"
      class="provider-card"
      :aria-label="`Provider ${index + 1}`"
    >
      <div class="provider-head">
        <h3 class="provider-title">{{ provider.name || `Provider ${index + 1}` }}</h3>
        <button type="button" class="btn-row danger" @click="removeProvider(index)">Remove</button>
      </div>
      <div class="option-grid">
        <div class="option-field">
          <label :for="`prov-name-${index}`">Name</label>
          <input
            :id="`prov-name-${index}`"
            v-model="provider.name"
            type="text"
            autocomplete="off"
            :aria-invalid="Boolean(err(errors, index, 'name'))"
          />
          <p v-if="err(errors, index, 'name')" class="field-error" role="alert">
            {{ err(errors, index, 'name') }}
          </p>
        </div>
        <div class="option-field">
          <label :for="`prov-display-${index}`">Display name</label>
          <input :id="`prov-display-${index}`" v-model="provider.displayName" type="text" />
        </div>
        <div class="option-field">
          <label :for="`prov-client-${index}`">Client ID</label>
          <input
            :id="`prov-client-${index}`"
            v-model="provider.clientId"
            type="text"
            autocomplete="off"
            :aria-invalid="Boolean(err(errors, index, 'clientId'))"
          />
          <p v-if="err(errors, index, 'clientId')" class="field-error" role="alert">
            {{ err(errors, index, 'clientId') }}
          </p>
        </div>
        <div class="option-field">
          <label :for="`prov-env-${index}`">Client secret variable</label>
          <input
            :id="`prov-env-${index}`"
            v-model="provider.clientSecretEnv"
            type="text"
            autocomplete="off"
            spellcheck="false"
            placeholder="GITHUB_CLIENT_SECRET"
            :aria-invalid="Boolean(err(errors, index, 'clientSecretEnv'))"
          />
          <p v-if="err(errors, index, 'clientSecretEnv')" class="field-error" role="alert">
            {{ err(errors, index, 'clientSecretEnv') }}
          </p>
        </div>
        <div class="option-field">
          <label :for="`prov-auth-${index}`">Authorization URL</label>
          <input
            :id="`prov-auth-${index}`"
            v-model="provider.authURL"
            type="url"
            spellcheck="false"
            :placeholder="oauth2Preset(provider.name).authURL"
            :aria-invalid="Boolean(err(errors, index, 'authURL'))"
          />
          <p v-if="err(errors, index, 'authURL')" class="field-error" role="alert">
            {{ err(errors, index, 'authURL') }}
          </p>
        </div>
        <div class="option-field">
          <label :for="`prov-token-${index}`">Token URL</label>
          <input
            :id="`prov-token-${index}`"
            v-model="provider.tokenURL"
            type="url"
            spellcheck="false"
            :placeholder="oauth2Preset(provider.name).tokenURL"
            :aria-invalid="Boolean(err(errors, index, 'tokenURL'))"
          />
          <p v-if="err(errors, index, 'tokenURL')" class="field-error" role="alert">
            {{ err(errors, index, 'tokenURL') }}
          </p>
        </div>
        <div class="option-field">
          <label :for="`prov-user-${index}`">User info URL</label>
          <input
            :id="`prov-user-${index}`"
            v-model="provider.userInfoURL"
            type="url"
            spellcheck="false"
            :placeholder="oauth2Preset(provider.name).userInfoURL"
            :aria-invalid="Boolean(err(errors, index, 'userInfoURL'))"
          />
          <p v-if="err(errors, index, 'userInfoURL')" class="field-error" role="alert">
            {{ err(errors, index, 'userInfoURL') }}
          </p>
        </div>
        <div class="option-field">
          <label :for="`prov-scopes-${index}`">Scopes</label>
          <input
            :id="`prov-scopes-${index}`"
            v-model="provider.scopes"
            type="text"
            autocomplete="off"
            spellcheck="false"
            :disabled="provider.noScopes"
            :placeholder="presetScopes(provider.name) || 'openid email profile'"
          />
          <p class="option-hint">
            {{
              provider.noScopes
                ? 'No scope is requested. Uncheck the option below to use the provider defaults.'
                : 'Leave blank to use the provider defaults.'
            }}
          </p>
          <label class="option-check">
            <input v-model="provider.noScopes" type="checkbox" @change="provider.scopes = ''" />
            Request no scopes
          </label>
        </div>
      </div>
      <label class="option-check">
        <input v-model="provider.pkce" type="checkbox" />
        Use PKCE (recommended)
      </label>
    </article>

    <button type="button" class="btn-secondary add-provider" @click="addProvider">
      Add provider
    </button>
  </fieldset>
</template>

<style scoped>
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

.provider-card {
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: 12px;
  display: grid;
  gap: 10px;
  background: var(--bg);
}

.provider-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.provider-title {
  margin: 0;
  font-size: 14px;
}

.add-provider {
  justify-self: start;
}
</style>
