import { createApp, watch } from 'vue'
import App from './App.vue'
import { configureApi } from './lib/api'
import { authState, clearSession, logout, restoreSession, scheduleExpiry } from './lib/auth'
import { createAppRouter } from './router'
import './styles.css'
import './styles/admin-base.css'
import './styles/admin-forms.css'
import './styles/admin-records.css'
import './styles/admin-record-form.css'
import './styles/admin-record-fields.css'

const router = createAppRouter()

configureApi({
  getToken: () => authState.token,
  onUnauthorized: () => {
    if (!authState.token) {
      return
    }
    clearSession()
    void router.replace({
      name: 'login',
      query: { redirect: router.currentRoute.value.fullPath },
    })
  },
})

scheduleExpiry(() => {
  logout()
  void router.replace({ name: 'login' })
})
watch(
  () => authState.expiresAt,
  () => {
    scheduleExpiry(() => {
      logout()
      void router.replace({ name: 'login' })
    })
  },
)

const restored = restoreSession()
void restored.finally(() => {
  const app = createApp(App)
  app.use(router)
  app.mount('#app')
})
