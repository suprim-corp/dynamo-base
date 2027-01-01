import assert from 'node:assert/strict'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import type { Router } from 'vue-router'
import { defineComponent } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import CollectionEditView from './CollectionEditView.vue'
import type { CollectionRecord } from '../lib/collections'
import {
  jsonResponse,
  mockFetch,
  SETTINGS_RESPONSE,
  urlPath,
  type ElementScope,
} from '../test_utils'

export const existingPosts: CollectionRecord = {
  id: 'col_posts',
  name: 'posts',
  type: 'base',
  fields: [
    { id: 'f_id', name: 'id', type: 'text', system: true, primaryKey: true },
    { id: 'f_title', name: 'title', type: 'text', required: true, indexed: true },
  ],
  listRule: '',
  viewRule: null,
  createRule: '@request.auth.id != ""',
  updateRule: null,
  deleteRule: null,
}

const Stub = defineComponent({ template: '<div />' })

export interface MountedEditor {
  wrapper: VueWrapper
  router: Router
}

export type EditorHandler = (
  path: string,
  method: string,
  init?: RequestInit,
) => Response | undefined

export async function mountEditorAt(path: string): Promise<MountedEditor> {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: Stub },
      { path: '/collections', name: 'collections', component: Stub },
      { path: '/logs', name: 'logs', component: Stub },
      { path: '/backups', name: 'backups', component: Stub },
      { path: '/realtime', name: 'realtime', component: Stub },
      { path: '/settings', name: 'settings', component: Stub },
      { path: '/collections/new', name: 'collection-new', component: CollectionEditView },
      {
        path: '/collections/:collection',
        name: 'collection-edit',
        component: CollectionEditView,
      },
      {
        path: '/collections/:collection/records',
        name: 'records',
        component: Stub,
      },
    ],
  })
  await router.push(path)
  await router.isReady()
  const Root = defineComponent({ template: '<RouterView />' })
  const wrapper = mount(Root, { global: { plugins: [router] } })
  await flushPromises()
  return { wrapper, router }
}

export function editorApi(handler: EditorHandler) {
  return mockFetch((url, init) => {
    const method = init?.method ?? 'GET'
    const path = urlPath(url)
    if (path === '/api/settings') {
      return jsonResponse(200, SETTINGS_RESPONSE)
    }
    return handler(path, method, init)
  })
}

export function listResponse(items: CollectionRecord[]): Response {
  return jsonResponse(200, {
    page: 1,
    perPage: 1000,
    totalItems: items.length,
    totalPages: 1,
    items,
  })
}

export function buttonByText(scope: ElementScope, text: string) {
  const buttons = scope.findAll('button')
  const button = buttons.find((candidate) => {
    const label = candidate.text()
    return label === text
  })
  assert.ok(button, `missing button ${text}`)
  return button
}

export async function clickButton(scope: ElementScope, text: string): Promise<void> {
  const button = buttonByText(scope, text)
  await button.trigger('click')
}

export async function setCheckbox(
  scope: ElementScope,
  label: string,
  value: boolean,
): Promise<void> {
  const labels = scope.findAll('label')
  const match = labels.find((candidate) => {
    const text = candidate.text()
    return text.includes(label)
  })
  assert.ok(match, `missing checkbox ${label}`)
  const input = match.find('input[type="checkbox"]')
  await input.setValue(value)
}

export async function setRuleMode(
  wrapper: VueWrapper,
  ruleKey: string,
  mode: string,
): Promise<void> {
  const input = wrapper.get(`#rule-${ruleKey}-${mode}`)
  await input.setValue(true)
}
