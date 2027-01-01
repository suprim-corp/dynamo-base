import { assert, client, isClientError, step } from "./harness.mjs"

export async function runBatchFlow(adminPb, baseUrl) {
  const records = adminPb.collection("sdk_batch")
  let existing
  let doomed

  await step("pb.createBatch() is rejected while batch is disabled", async () => {
    await adminPb.collections.create({
      name: "sdk_batch",
      type: "base",
      fields: [
        { name: "title", type: "text", required: true },
        { name: "views", type: "number" },
        { name: "doc", type: "file", maxSelect: 1, maxSize: 4096 },
      ],
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "",
      deleteRule: null,
    })
    existing = await records.create({ title: "existing" })
    doomed = await records.create({ title: "doomed" })

    const batch = adminPb.createBatch()
    const posts = batch.collection("sdk_batch")
    posts.create({ title: "blocked" })
    await assert.rejects(batch.send(), isClientError(403))
    await adminPb.settings.update({ batch: { enabled: true } })
  })

  await step("pb.createBatch() commits create, update, upsert, delete and files together", async () => {
    const batch = adminPb.createBatch()
    const posts = batch.collection("sdk_batch")
    const doc = new File(["batch file"], "b.txt", { type: "text/plain" })
    posts.create({ id: "sdkbatch0000001", title: "created", doc })
    posts.update("sdkbatch0000001", { views: 3 })
    posts.update(existing.id, { title: "updated" })
    posts.upsert({ id: existing.id, views: 9 })
    posts.upsert({ title: "upserted" })
    posts.delete(doomed.id)
    const results = await batch.send()

    const statuses = results.map((r) => r.status)
    assert.deepEqual(statuses, [200, 200, 200, 200, 200, 204])
    const created = results[0].body
    assert.equal(results[1].body.views, 3)
    assert.ok(created.doc.endsWith("_b.txt"))
    const fileUrl = adminPb.files.getURL(created, created.doc)
    const fileRes = await fetch(fileUrl)
    assert.equal(await fileRes.text(), "batch file")

    const updated = await records.getOne(existing.id)
    assert.equal(updated.title, "updated")
    assert.equal(updated.views, 9)
    await assert.rejects(records.getOne(doomed.id), isClientError(404))
  })

  await step("a failing request rolls back the whole batch", async () => {
    const before = await records.getFullList()
    const batch = adminPb.createBatch()
    const posts = batch.collection("sdk_batch")
    posts.create({ title: "never stored" })
    posts.update(existing.id, { title: "never applied" })
    posts.create({ views: 1 })
    await assert.rejects(batch.send(), isClientError(400, (err) => {
      const failed = err.response.data.requests["2"]
      assert.equal(failed.code, "batch_request_failed")
      assert.equal(failed.response.status, 400)
    }))
    const after = await records.getFullList()
    assert.equal(after.length, before.length)
    const unchanged = await records.getOne(existing.id)
    assert.equal(unchanged.title, "updated")
  })

  await step("batch requests keep per-request API rules for guests", async () => {
    const guest = client(baseUrl)
    const batch = guest.createBatch()
    const posts = batch.collection("sdk_batch")
    posts.create({ title: "guest create" })
    posts.delete(existing.id)
    await assert.rejects(batch.send(), isClientError(400, (err) => {
      const failed = err.response.data.requests["1"]
      assert.equal(failed.response.status, 403)
    }))
    const all = await records.getFullList()
    const titles = all.map((r) => r.title)
    assert.ok(!titles.includes("guest create"))
  })
}
