import assert from "node:assert/strict"
import PocketBase, { ClientResponseError } from "pocketbase"

export { assert, PocketBase, ClientResponseError }

export function client(baseUrl) {
  const c = new PocketBase(baseUrl)
  c.autoCancellation(false)
  return c
}

export function isClientError(status, check) {
  return (err) => {
    assert.ok(err instanceof ClientResponseError, `expected ClientResponseError, got ${err}`)
    assert.equal(err.status, status, `expected status ${status}, got ${err.status}: ${err.message}`)
    if (check) {
      check(err)
    }
    return true
  }
}

let stepCount = 0

export async function step(name, fn) {
  await fn()
  stepCount += 1
  console.log(`ok ${stepCount} - ${name}`)
}

export function totalSteps() {
  return stepCount
}
