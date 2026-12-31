import assert from 'node:assert/strict'
import { mount } from '@vue/test-utils'
import { afterEach, describe, it, vi } from 'vitest'
import FileFieldInput from './FileFieldInput.vue'
import type { CollectionField } from '../lib/collections'

function fileField(overrides: Partial<CollectionField> = {}): CollectionField {
  return {
    name: 'photos',
    type: 'file',
    maxSelect: 2,
    maxSize: 1024,
    mimeTypes: ['image/png'],
    protected: false,
    ...overrides,
  }
}

async function chooseFiles(wrapper: ReturnType<typeof mount>, files: File[]): Promise<void> {
  const input = wrapper.get('input[type="file"]')
  Object.defineProperty(input.element, 'files', {
    value: files,
    configurable: true,
  })
  await input.trigger('change')
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('FileFieldInput', () => {
  it('lists existing files with preview and download links and marks removals', async () => {
    const wrapper = mount(FileFieldInput, {
      props: {
        field: fileField(),
        modelValue: { existing: ['pic.png'], removed: [], files: [] },
        collectionId: 'col_posts',
        recordId: 'rec1',
      },
    })
    const image = wrapper.get('img.file-thumb')
    assert.equal(image.attributes('src'), '/api/files/col_posts/rec1/pic.png')
    const link = wrapper.get('a.file-link')
    assert.equal(link.attributes('href'), '/api/files/col_posts/rec1/pic.png?download=1')
    assert.match(wrapper.text(), /Maximum file size: 1 KB/)
    assert.match(wrapper.text(), /Allowed types: image\/png/)

    await wrapper.get('button[aria-label="Remove pic.png"]').trigger('click')
    assert.deepEqual(wrapper.emitted('update:modelValue')?.[0], [
      { existing: ['pic.png'], removed: ['pic.png'], files: [] },
    ])
  })

  it('restores removed files and requires a token for protected files', async () => {
    const wrapper = mount(FileFieldInput, {
      props: {
        field: fileField({ protected: true }),
        modelValue: { existing: ['secret.png'], removed: ['secret.png'], files: [] },
        collectionId: 'col_posts',
        recordId: 'rec1',
        fileToken: '',
      },
    })
    assert.match(wrapper.text(), /Will be removed on save\./)
    assert.equal(wrapper.find('a.file-link').exists(), false)
    await wrapper.get('button[aria-label="Restore secret.png"]').trigger('click')
    assert.deepEqual(wrapper.emitted('update:modelValue')?.[0], [
      { existing: ['secret.png'], removed: [], files: [] },
    ])

    await wrapper.setProps({ modelValue: { existing: ['secret.png'], removed: [], files: [] } })
    assert.match(wrapper.text(), /Waiting for a file token/)
    await wrapper.setProps({ fileToken: 'file-token' })
    assert.equal(
      wrapper.get('a.file-link').attributes('href'),
      '/api/files/col_posts/rec1/secret.png?token=file-token&download=1',
    )
  })

  it('queues new files and enforces maxSelect for multi-file fields', async () => {
    const wrapper = mount(FileFieldInput, {
      props: {
        field: fileField(),
        modelValue: { existing: ['one.png'], removed: [], files: [] },
        collectionId: 'col_posts',
        recordId: 'rec1',
      },
    })
    const first = new File(['a'], 'two.png', { type: 'image/png' })
    const second = new File(['b'], 'three.png', { type: 'image/png' })
    await chooseFiles(wrapper, [first, second])
    const emitted = wrapper.emitted('update:modelValue')?.[0]?.[0] as {
      files: File[]
    }
    assert.equal(emitted.files.length, 1)
    assert.equal(emitted.files[0].name, 'two.png')
    assert.match(wrapper.text(), /Only 1 more file\(s\) can be added/)

    await wrapper.setProps({
      modelValue: { existing: ['one.png'], removed: [], files: [first] },
    })
    await wrapper.get('button[aria-label="Remove queued file two.png"]').trigger('click')
    assert.deepEqual(wrapper.emitted('update:modelValue')?.at(-1)?.[0], {
      existing: ['one.png'],
      removed: [],
      files: [],
    })
  })

  it('replaces and marks the existing file as removed for single-file fields', async () => {
    const wrapper = mount(FileFieldInput, {
      props: {
        field: fileField({ maxSelect: 1 }),
        modelValue: { existing: ['old.png'], removed: [], files: [] },
        collectionId: 'col_posts',
        recordId: 'rec1',
      },
    })
    const file = new File(['x'], 'new.png', { type: 'image/png' })
    await chooseFiles(wrapper, [file])
    assert.deepEqual(wrapper.emitted('update:modelValue')?.[0], [
      { existing: ['old.png'], removed: ['old.png'], files: [file] },
    ])
  })

  it('drops the queued replacement when restoring an existing single file', async () => {
    const file = new File(['x'], 'new.png', { type: 'image/png' })
    const wrapper = mount(FileFieldInput, {
      props: {
        field: fileField({ maxSelect: 1 }),
        modelValue: { existing: ['old.png'], removed: ['old.png'], files: [file] },
        collectionId: 'col_posts',
        recordId: 'rec1',
      },
    })
    await wrapper.get('button[aria-label="Restore old.png"]').trigger('click')
    assert.deepEqual(wrapper.emitted('update:modelValue')?.[0], [
      { existing: ['old.png'], removed: [], files: [] },
    ])
  })
})
