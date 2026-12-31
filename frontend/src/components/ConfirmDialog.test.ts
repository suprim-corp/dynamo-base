import assert from 'node:assert/strict'
import { mount } from '@vue/test-utils'
import { afterEach, describe, it } from 'vitest'
import { nextTick } from 'vue'
import ConfirmDialog from './ConfirmDialog.vue'

let trigger: HTMLButtonElement | null = null

afterEach(() => {
  trigger?.remove()
  trigger = null
  document.body.innerHTML = ''
})

describe('ConfirmDialog', () => {
  it('traps tab focus and restores focus to the trigger on close', async () => {
    trigger = document.createElement('button')
    trigger.textContent = 'Delete'
    document.body.appendChild(trigger)
    trigger.focus()
    assert.equal(document.activeElement, trigger)

    const wrapper = mount(ConfirmDialog, {
      props: { open: false, title: 'Delete collection', message: 'Are you sure?' },
      attachTo: document.body,
    })
    await wrapper.setProps({ open: true })
    await nextTick()

    const buttons = wrapper.findAll('button')
    assert.equal(buttons.length, 2)
    const cancel = buttons[0].element as HTMLButtonElement
    const confirm = buttons[1].element as HTMLButtonElement
    assert.equal(document.activeElement, cancel)

    confirm.focus()
    const forward = new KeyboardEvent('keydown', { key: 'Tab', cancelable: true })
    document.dispatchEvent(forward)
    assert.equal(forward.defaultPrevented, true)
    assert.equal(document.activeElement, cancel)

    cancel.focus()
    const backward = new KeyboardEvent('keydown', {
      key: 'Tab',
      shiftKey: true,
      cancelable: true,
    })
    document.dispatchEvent(backward)
    assert.equal(backward.defaultPrevented, true)
    assert.equal(document.activeElement, confirm)

    const escape = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true })
    document.dispatchEvent(escape)
    assert.equal(wrapper.emitted('cancel')?.length, 1)

    await wrapper.setProps({ open: false })
    await nextTick()
    assert.equal(document.activeElement, trigger)
    wrapper.unmount()
  })
})
