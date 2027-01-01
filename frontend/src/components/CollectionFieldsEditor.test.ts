import assert from 'node:assert/strict'
import { mount } from '@vue/test-utils'
import { describe, it } from 'vitest'
import { defineComponent, nextTick, reactive, ref } from 'vue'
import CollectionFieldsEditor from './CollectionFieldsEditor.vue'
import { createField, editableField, type EditableField } from '../lib/collection_field_types'
import type { CollectionRecord } from '../lib/collections'

const targets: CollectionRecord[] = [
  { id: 'col_authors', name: 'authors', type: 'base' },
  { id: 'col_tags', name: 'tags', type: 'auth' },
]

interface HostVm {
  fields: EditableField[]
}

function mountEditor(
  initial: EditableField[],
  errors: Record<string, string> = {},
  sectionError = '',
) {
  const Host = defineComponent({
    components: { CollectionFieldsEditor },
    setup() {
      const fields = ref<EditableField[]>(initial)
      const fieldErrors = reactive(errors)
      return { fields, fieldErrors, sectionError, targets }
    },
    template: `
      <CollectionFieldsEditor
        v-model:fields="fields"
        :targets="targets"
        :errors="fieldErrors"
        :section-error="sectionError"
      />
    `,
  })
  const wrapper = mount(Host)
  return { wrapper, vm: wrapper.vm as unknown as HostVm }
}

describe('CollectionFieldsEditor', () => {
  it('shows system fields read-only and adds a new user field', async () => {
    const system = editableField({ id: 'f_id', name: 'id', type: 'text', system: true })
    const { wrapper, vm } = mountEditor([system])
    assert.match(wrapper.text(), /Managed by the server/)
    assert.equal(wrapper.findAll('article.field-card').length, 0)

    const buttons = wrapper.findAll('button')
    const addButton = buttons.find((button) => {
      const text = button.text()
      return text === 'Add field'
    })
    assert.ok(addButton)
    await addButton.trigger('click')
    assert.equal(vm.fields.length, 2)
    assert.equal(vm.fields[1].name, 'field1')

    const nameInput = wrapper.get(`#field-name-${vm.fields[1].clientKey}`)
    await nameInput.setValue('views')
    assert.equal(vm.fields[1].name, 'views')
  })

  it('switches field type and updates type-specific options', async () => {
    const first = createField('text', 'field1')
    const { wrapper, vm } = mountEditor([first])
    const clientKey = first.clientKey

    const typeSelect = wrapper.get(`#field-type-${clientKey}`)
    await typeSelect.setValue('number')
    await nextTick()
    assert.equal(vm.fields[0].type, 'number')
    assert.match(wrapper.text(), /Max value/)
    const patternInput = wrapper.find(`#${clientKey}-pattern`)
    assert.equal(patternInput.exists(), false)

    const typeSwitch = wrapper.get(`#field-type-${clientKey}`)
    await typeSwitch.setValue('select')
    await nextTick()
    const valuesInput = wrapper.get(`#${clientKey}-values`)
    await valuesInput.setValue('draft\npublished\n')
    assert.deepEqual(vm.fields[0].values, ['draft', 'published'])
    assert.match(wrapper.text(), /Indexed/)
    const maxSelectInput = wrapper.get(`#${clientKey}-maxSelect`)
    await maxSelectInput.setValue('2')
    await nextTick()
    assert.equal(vm.fields[0].maxSelect, 2)
    assert.doesNotMatch(wrapper.text(), /Indexed/)

    await typeSwitch.setValue('relation')
    await nextTick()
    assert.equal(vm.fields[0].type, 'relation')
    const targetSelect = wrapper.get(`#${clientKey}-target`)
    await targetSelect.setValue('col_authors')
    assert.equal(vm.fields[0].collectionId, 'col_authors')
    assert.match(wrapper.text(), /Cascade delete related records/)
  })

  it('toggles indexed and common flags', async () => {
    const first = createField('text', 'title')
    const { wrapper, vm } = mountEditor([first])
    const checks = wrapper.findAll('input[type="checkbox"]')
    assert.equal(checks.length, 3)
    await checks[0].setValue(true)
    await checks[1].setValue(true)
    await checks[2].setValue(true)
    assert.equal(vm.fields[0].required, true)
    assert.equal(vm.fields[0].hidden, true)
    assert.equal(vm.fields[0].indexed, true)
  })

  it('reorders and removes user fields without moving system fields', async () => {
    const first = createField('text', 'first')
    const second = createField('text', 'second')
    const system = editableField({ id: 'f_tail', name: 'tokenKey', type: 'text', system: true })
    const { wrapper, vm } = mountEditor([first, second, system])

    const moveDown = wrapper.get(`button[aria-label="Move down first"]`)
    await moveDown.trigger('click')
    assert.deepEqual(
      vm.fields.map((field) => field.name),
      ['second', 'first', 'tokenKey'],
    )
    const lastMoveDown = wrapper.get(`button[aria-label="Move down first"]`)
    assert.equal((lastMoveDown.element as HTMLButtonElement).disabled, true)

    const moveUp = wrapper.get(`button[aria-label="Move up first"]`)
    await moveUp.trigger('click')
    assert.deepEqual(
      vm.fields.map((field) => field.name),
      ['first', 'second', 'tokenKey'],
    )
    const firstMoveUp = wrapper.get(`button[aria-label="Move up first"]`)
    assert.equal((firstMoveUp.element as HTMLButtonElement).disabled, true)

    const remove = wrapper.get(`button[aria-label="Remove second"]`)
    await remove.trigger('click')
    assert.deepEqual(
      vm.fields.map((field) => field.name),
      ['first', 'tokenKey'],
    )
  })

  it('names reorder buttons starting with their visible text', () => {
    const { wrapper } = mountEditor([createField('text', 'title'), createField('text', 'body')])
    for (const button of wrapper.findAll('button')) {
      const visible = button.text()
      if (visible !== 'Move up' && visible !== 'Move down') {
        continue
      }
      const label = button.attributes('aria-label') ?? ''
      assert.ok(label.startsWith(visible), `"${label}" must start with "${visible}"`)
    }
    const moveUpBody = wrapper.find(`button[aria-label="Move up body"]`)
    assert.ok(moveUpBody.exists())
    const moveDownTitle = wrapper.find(`button[aria-label="Move down title"]`)
    assert.ok(moveDownTitle.exists())
  })

  it('renders section and per-field validation errors', () => {
    const first = createField('text', '')
    const { wrapper } = mountEditor(
      [first],
      { [first.clientKey]: 'Enter a field name.' },
      'Field "x" references an unknown collection.',
    )
    assert.match(wrapper.text(), /Field "x" references an unknown collection\./)
    assert.match(wrapper.text(), /Enter a field name\./)
  })
})
