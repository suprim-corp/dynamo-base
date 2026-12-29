import assert from "node:assert/strict"
import { client, step } from "./harness.mjs"

export async function runIndexFlow(adminPb, baseUrl) {
  await step("indexed collection keeps indexed flags", async () => {
    const col = await adminPb.collections.create({
      name: "sdk_indexed",
      type: "base",
      fields: [
        { name: "title", type: "text", required: true, indexed: true },
        { name: "views", type: "number", indexed: true },
      ],
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "",
      deleteRule: "",
    })
    const names = col.fields.map((f) => f.name)
    assert.deepEqual(names, ["id", "title", "views"])
    const titleField = col.fields.find((f) => f.name === "title")
    const viewsField = col.fields.find((f) => f.name === "views")
    assert.equal(titleField.indexed, true)
    assert.equal(viewsField.indexed, true)
  })

  const pb = client(baseUrl)
  const records = pb.collection("sdk_indexed")
  let alpha
  let beta
  let gamma

  await step("indexed fields back sorted and filtered queries", async () => {
    alpha = await records.create({ title: "alpha", views: 10 })
    beta = await records.create({ title: "beta", views: 20 })
    gamma = await records.create({ title: "gamma" })

    const byViews = await records.getList(1, 10, { sort: "views" })
    const titles = byViews.items.map((r) => r.title)
    assert.deepEqual(titles, ["gamma", "alpha", "beta"])

    const range = await records.getList(1, 10, {
      filter: pb.filter("views >= {:min}", { min: 10 }),
      sort: "-views",
    })
    const rangeTitles = range.items.map((r) => r.title)
    assert.deepEqual(rangeTitles, ["beta", "alpha"])
    assert.equal(range.totalItems, 2)
  })

  await step("updating an indexed value reconciles index entries", async () => {
    await records.update(alpha.id, { views: 30, title: "omega" })

    const oldTitle = await records.getList(1, 10, {
      filter: pb.filter("title = {:title}", { title: "alpha" }),
    })
    assert.equal(oldTitle.totalItems, 0)

    const newTitle = await records.getList(1, 10, {
      filter: pb.filter("title = {:title}", { title: "omega" }),
    })
    assert.equal(newTitle.totalItems, 1)

    const byViews = await records.getList(1, 10, { sort: "-views" })
    const titles = byViews.items.map((r) => r.title)
    assert.deepEqual(titles, ["omega", "beta", "gamma"])
  })

  await step("cursor pagination walks sorted indexed results", async () => {
    const firstURL = `${baseUrl}/api/collections/sdk_indexed/records?sort=views&perPage=2&cursor=`
    const firstRes = await fetch(firstURL)
    assert.equal(firstRes.status, 200)
    const firstPage = await firstRes.json()
    const firstTitles = firstPage.items.map((r) => r.title)
    assert.deepEqual(firstTitles, ["gamma", "beta"])
    assert.equal(firstPage.totalItems, -1)
    assert.equal(firstPage.totalPages, -1)
    assert.ok(firstPage.nextCursor)

    const cursor = encodeURIComponent(firstPage.nextCursor)
    const secondURL = `${baseUrl}/api/collections/sdk_indexed/records?sort=views&perPage=2&cursor=${cursor}`
    const secondRes = await fetch(secondURL)
    assert.equal(secondRes.status, 200)
    const secondPage = await secondRes.json()
    const secondTitles = secondPage.items.map((r) => r.title)
    assert.deepEqual(secondTitles, ["omega"])
    assert.equal(secondPage.nextCursor, undefined)
  })

  await step("deleting an indexed record removes it from index queries", async () => {
    await records.delete(beta.id)
    const gone = await records.getList(1, 10, {
      filter: pb.filter("views = {:views}", { views: 20 }),
    })
    assert.equal(gone.totalItems, 0)
    assert.equal(gamma.id.length, 15)
  })

  await step("invalid cursor is rejected with a cursor validation error", async () => {
    const badURL = `${baseUrl}/api/collections/sdk_indexed/records?sort=views&cursor=!!bad`
    const badRes = await fetch(badURL)
    assert.equal(badRes.status, 400)
    const badBody = await badRes.json()
    assert.ok(badBody.data.cursor)
  })
}
