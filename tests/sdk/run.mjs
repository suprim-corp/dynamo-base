// End-to-end compatibility test using the official PocketBase JS SDK.
// Usage: DYNAMO_BASE_URL=http://127.0.0.1:8090 \
//        POCKETBASE_SUPERUSER_EMAIL=... POCKETBASE_SUPERUSER_PASSWORD=... \
//        bun tests/sdk/run.mjs   (or node tests/sdk/run.mjs)
import { EventSource } from "eventsource"
import { assert, client, isClientError, step, totalSteps } from "./harness.mjs"
import { runAuthFlow } from "./auth-flow.mjs"
import { runIndexFlow } from "./index-flow.mjs"
import { runFileFlow } from "./file-flow.mjs"
import { runRealtimeFlow } from "./realtime-flow.mjs"
import { runRelationFlow } from "./relation-flow.mjs"
import { runEmailFlow } from "./email-flow.mjs"
import { runOTPFlow } from "./otp-flow.mjs"
import { runTOTPFlow } from "./totp-flow.mjs"
import { runOAuth2Flow } from "./oauth2-flow.mjs"
import { runBatchFlow } from "./batch-flow.mjs"

if (typeof globalThis.EventSource === "undefined") {
  globalThis.EventSource = EventSource
}

const baseUrl = process.env.DYNAMO_BASE_URL
const adminEmail = process.env.POCKETBASE_SUPERUSER_EMAIL
const adminPassword = process.env.POCKETBASE_SUPERUSER_PASSWORD
if (!baseUrl || !adminEmail || !adminPassword) {
  console.error("DYNAMO_BASE_URL, POCKETBASE_SUPERUSER_EMAIL and POCKETBASE_SUPERUSER_PASSWORD are required")
  process.exit(2)
}

const pb = client(baseUrl)

await step("health.check() returns 200", async () => {
  const health = await pb.health.check()
  assert.equal(health.code, 200)
  assert.equal(typeof health.message, "string")
})

await step("superuser authWithPassword populates the auth store", async () => {
  const auth = await pb
    .collection("_superusers")
    .authWithPassword(adminEmail, adminPassword)
  assert.ok(auth.token)
  assert.equal(auth.record.email, adminEmail)
  assert.equal(pb.authStore.isValid, true)
  assert.equal(pb.authStore.record.email, adminEmail)
})

await step("collections.getList returns the search envelope", async () => {
  const list = await pb.collections.getList(1, 50, { sort: "-created" })
  assert.equal(list.page, 1)
  assert.equal(list.perPage, 50)
  assert.ok(list.totalItems >= 1)
  assert.ok(list.items.some((c) => c.name === "_superusers"))
})

let postsCollection
const posts = pb.collection("sdk_posts")

await step("collections.create injects the system id field", async () => {
  postsCollection = await pb.collections.create({
    name: "sdk_posts",
    type: "base",
    fields: [
      { name: "title", type: "text", required: true },
      { name: "views", type: "number" },
      { name: "tags", type: "select", maxSelect: 3 },
    ],
    listRule: "",
    viewRule: "",
    createRule: "",
    updateRule: "",
    deleteRule: null,
  })
  assert.equal(postsCollection.name, "sdk_posts")
  assert.equal(postsCollection.id.length, 15)
  assert.deepEqual(
    postsCollection.fields.map((f) => f.name),
    ["id", "title", "views", "tags"],
  )
  assert.equal(postsCollection.fields[0].primaryKey, true)
  assert.equal(postsCollection.listRule, "")
  assert.equal(postsCollection.deleteRule, null)
})

await step("collections.getOne resolves a collection by name", async () => {
  const got = await pb.collections.getOne("sdk_posts")
  assert.equal(got.id, postsCollection.id)
})

let first
let second

await step("records.create stores schema and system fields", async () => {
  first = await posts.create({ title: "Hello World", views: 10, tags: ["news", "go"] })
  second = await posts.create({ title: "Second Post", views: 20 })
  assert.match(first.id, /^[a-z0-9]{15}$/)
  assert.equal(first.collectionId, postsCollection.id)
  assert.equal(first.collectionName, "sdk_posts")
  assert.equal(first.title, "Hello World")
  assert.equal(first.views, 10)
  assert.deepEqual(first.tags, ["news", "go"])
  assert.equal(typeof first.created, "string")
})

await step("records.create rejects unknown fields with 400 field errors", async () => {
  await assert.rejects(
    posts.create({ title: "Bad", bogus: 1 }),
    isClientError(400, (err) => {
      assert.equal(err.response.data.bogus.message, "Unknown or invalid field.")
    }),
  )
})

await step("records.getList supports pb.filter placeholders and sort", async () => {
  const list = await posts.getList(1, 10, {
    filter: pb.filter("views >= {:min} && title ~ {:term}", { min: 15, term: "second" }),
    sort: "-views",
  })
  assert.equal(list.totalItems, 1)
  assert.equal(list.items[0].title, "Second Post")
})

await step("records.getList returns the pagination envelope", async () => {
  const page2 = await posts.getList(2, 1, { sort: "views" })
  assert.equal(page2.page, 2)
  assert.equal(page2.perPage, 1)
  assert.equal(page2.totalItems, 2)
  assert.equal(page2.totalPages, 2)
  assert.equal(page2.items.length, 1)
  assert.equal(page2.items[0].title, "Second Post")
})

await step("records.getFullList fetches all records", async () => {
  const all = await posts.getFullList({ sort: "views" })
  assert.deepEqual(
    all.map((r) => r.title),
    ["Hello World", "Second Post"],
  )
})

await step("records.getFirstListItem finds a single match", async () => {
  const found = await posts.getFirstListItem(pb.filter("title = {:title}", { title: "Hello World" }))
  assert.equal(found.id, first.id)
})

await step("records.update merges partial fields", async () => {
  const updated = await posts.update(first.id, { views: 11 })
  assert.equal(updated.views, 11)
  assert.equal(updated.title, "Hello World")
})

await step("records.getOne supports fields projection", async () => {
  const partial = await posts.getOne(first.id, { fields: "id,title" })
  const keys = Object.keys(partial)
  keys.sort()
  assert.deepEqual(keys, ["id", "title"])
  assert.equal(partial.title, "Hello World")
})

await step("records.create and records.update support fields projection", async () => {
  const created = await posts.create({ id: "partial00000001", title: "Partial", views: 1 }, { fields: "id,title" })
  const createdKeys = Object.keys(created)
  createdKeys.sort()
  assert.deepEqual(createdKeys, ["id", "title"])

  const updated = await posts.update(first.id, { views: 12 }, { fields: "id,views" })
  const updatedKeys = Object.keys(updated)
  updatedKeys.sort()
  assert.deepEqual(updatedKeys, ["id", "views"])
  assert.equal(updated.views, 12)

  await posts.delete("partial00000001")
})

await step("guest delete is rejected by a null deleteRule", async () => {
  const guest = client(baseUrl)
  await assert.rejects(
    guest
      .collection("sdk_posts")
      .delete(second.id),
    isClientError(403),
  )
})

await step("superuser delete removes the record", async () => {
  await posts.delete(second.id)
  await assert.rejects(posts.getOne(second.id), isClientError(404))
})

await runAuthFlow(pb, baseUrl)
await runIndexFlow(pb, baseUrl)
await runRelationFlow(pb, baseUrl)
await runFileFlow(pb, baseUrl)
await runRealtimeFlow(pb, baseUrl)
await runBatchFlow(pb, baseUrl)
const mailDir = process.env.POCKETBASE_MAIL_DIR
if (mailDir) {
  await runEmailFlow(pb, baseUrl, mailDir)
  await runOTPFlow(pb, baseUrl, mailDir)
  await runTOTPFlow(pb, baseUrl)
}
if (process.env.POCKETBASE_OAUTH2_MOCK_URL) {
  await runOAuth2Flow(pb, baseUrl)
}

console.log(`ALL ${totalSteps()} POCKETBASE SDK STEPS PASSED`)
process.exit(0)
