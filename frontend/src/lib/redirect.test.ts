import assert from 'node:assert/strict'
import { describe, it } from 'vitest'
import { safeRedirect } from './redirect'

describe('safeRedirect', () => {
  it.each([
    [undefined, '/'],
    ['', '/'],
    ['https://evil.example/steal', '/'],
    ['//evil.example/steal', '/'],
    ['/\\evil.example', '/'],
    ['javascript:alert(1)', '/'],
    ['/collections?filter=name', '/collections?filter=name'],
    ['/records/123#section', '/records/123#section'],
    ['/_/settings', '/settings'],
    ['/_/', '/'],
    ['/line\nbreak', '/'],
  ])('maps %j to %j', (input, expected) => {
    assert.equal(safeRedirect(input), expected)
  })
})
