import {
  createRouter,
  createWebHistory,
  type RouteRecordRaw,
  type RouterHistory,
} from 'vue-router'
import { isSessionValid } from './lib/auth'
import BackupsView from './views/BackupsView.vue'
import CollectionEditView from './views/CollectionEditView.vue'
import CollectionsView from './views/CollectionsView.vue'
import HomeView from './views/HomeView.vue'
import LoginView from './views/LoginView.vue'
import LogsView from './views/LogsView.vue'
import NotFoundView from './views/NotFoundView.vue'
import RealtimeView from './views/RealtimeView.vue'
import RecordEditorView from './views/RecordEditorView.vue'
import RecordsView from './views/RecordsView.vue'
import SettingsView from './views/SettingsView.vue'

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'login',
    component: LoginView,
    meta: { guestOnly: true, title: 'Sign in' },
  },
  {
    path: '/',
    name: 'home',
    component: HomeView,
    meta: { requiresAuth: true, title: 'Overview' },
  },
  {
    path: '/collections',
    name: 'collections',
    component: CollectionsView,
    meta: { requiresAuth: true, title: 'Collections' },
  },
  {
    path: '/collections/new',
    name: 'collection-new',
    component: CollectionEditView,
    meta: { requiresAuth: true, title: 'New collection' },
  },
  {
    path: '/collections/:collection',
    name: 'collection-edit',
    component: CollectionEditView,
    meta: { requiresAuth: true, title: 'Edit collection' },
  },
  {
    path: '/collections/:collection/records',
    name: 'records',
    component: RecordsView,
    meta: { requiresAuth: true, title: 'Records' },
  },
  {
    path: '/collections/:collection/records/new',
    name: 'record-new',
    component: RecordEditorView,
    meta: { requiresAuth: true, title: 'New record' },
  },
  {
    path: '/collections/:collection/records/:id',
    name: 'record-edit',
    component: RecordEditorView,
    meta: { requiresAuth: true, title: 'Edit record' },
  },
  {
    path: '/settings',
    name: 'settings',
    component: SettingsView,
    meta: { requiresAuth: true, title: 'Settings' },
  },
  {
    path: '/logs',
    name: 'logs',
    component: LogsView,
    meta: { requiresAuth: true, title: 'Logs' },
  },
  {
    path: '/backups',
    name: 'backups',
    component: BackupsView,
    meta: { requiresAuth: true, title: 'Backups' },
  },
  {
    path: '/realtime',
    name: 'realtime',
    component: RealtimeView,
    meta: { requiresAuth: true, title: 'Realtime monitor' },
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'not-found',
    component: NotFoundView,
    meta: { title: 'Not found' },
  },
]

export function createAppRouter(
  history: RouterHistory = createWebHistory(import.meta.env.BASE_URL),
) {
  const router = createRouter({ history, routes })

  router.beforeEach((to) => {
    const authenticated = isSessionValid()
    if (to.meta.requiresAuth && !authenticated) {
      return { name: 'login', query: { redirect: to.fullPath } }
    }
    if (to.meta.guestOnly && authenticated) {
      return { name: 'home' }
    }
    return true
  })

  router.afterEach((to) => {
    const title = typeof to.meta.title === 'string' ? to.meta.title : ''
    document.title = title ? `${title} - DynamoBase Admin` : 'DynamoBase Admin'
  })

  return router
}
