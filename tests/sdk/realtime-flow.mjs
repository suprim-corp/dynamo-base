import assert from "node:assert/strict"
import { client, step } from "./harness.mjs"

function waitFor(events, predicate, timeoutMs = 5000) {
  return new Promise((resolve, reject) => {
    const started = Date.now()
    const timer = setInterval(() => {
      const found = events.find(predicate)
      if (found) {
        clearInterval(timer)
        resolve(found)
        return
      }
      if (Date.now() - started > timeoutMs) {
        clearInterval(timer)
        reject(new Error(`timed out waiting for realtime event; got ${JSON.stringify(events)}`))
      }
    }, 20)
  })
}

export async function runRealtimeFlow(adminPb, baseUrl) {
  await step("realtime wildcard subscription receives create, update and delete events", async () => {
    await adminPb.collections.create({
      name: "sdk_realtime",
      type: "base",
      fields: [
        { name: "title", type: "text", required: true },
        { name: "secret", type: "text", hidden: true },
      ],
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "",
      deleteRule: "",
    })
    const guest = client(baseUrl)
    const records = guest.collection("sdk_realtime")
    const events = []
    const unsubscribe = await records.subscribe("*", (event) => events.push(event))
    try {
      const created = await records.create({ title: "first", secret: "hidden" })
      const createEvent = await waitFor(
        events,
        (event) => event.action === "create" && event.record.id === created.id,
      )
      assert.equal(createEvent.record.title, "first")
      assert.equal(createEvent.record.secret, undefined)

      await records.update(created.id, { title: "changed" })
      const updateEvent = await waitFor(
        events,
        (event) => event.action === "update" && event.record.id === created.id,
      )
      assert.equal(updateEvent.record.title, "changed")

      await records.delete(created.id)
      const deleteEvent = await waitFor(
        events,
        (event) => event.action === "delete" && event.record.id === created.id,
      )
      assert.equal(deleteEvent.record.title, "changed")
    } finally {
      await unsubscribe()
    }
  })

  await step("realtime private collection events are only sent to authorized subscribers", async () => {
    await adminPb.collections.create({
      name: "sdk_realtime_private",
      type: "base",
      fields: [{ name: "title", type: "text", required: true }],
      listRule: null,
      viewRule: null,
      createRule: null,
      updateRule: null,
      deleteRule: null,
    })
    const guest = client(baseUrl)
    const guestEvents = []
    const adminEvents = []
    const unsubscribeGuest = await guest
      .collection("sdk_realtime_private")
      .subscribe("*", (event) => guestEvents.push(event))
    const unsubscribeAdmin = await adminPb
      .collection("sdk_realtime_private")
      .subscribe("*", (event) => adminEvents.push(event))
    try {
      const created = await adminPb
        .collection("sdk_realtime_private")
        .create({ title: "private" })
      const event = await waitFor(
        adminEvents,
        (item) => item.action === "create" && item.record.id === created.id,
      )
      assert.equal(event.record.title, "private")
      await new Promise((resolve) => setTimeout(resolve, 300))
      assert.deepEqual(guestEvents, [])
    } finally {
      await unsubscribeGuest()
      await unsubscribeAdmin()
    }
  })
}
