import { assert, client, isClientError, step } from "./harness.mjs"

export async function runFileFlow(adminPb, baseUrl) {
  const filesService = adminPb.collection("sdk_files")
  let collection
  let record

  await step("collections.create supports file fields", async () => {
    collection = await adminPb.collections.create({
      name: "sdk_files",
      type: "base",
      fields: [
        { name: "title", type: "text", required: true },
        {
          name: "avatar",
          type: "file",
          maxSelect: 1,
          maxSize: 4096,
          mimeTypes: ["text/plain", "image/png"],
        },
        { name: "gallery", type: "file", maxSelect: 3, maxSize: 4096 },
        { name: "secret", type: "file", maxSelect: 1, maxSize: 4096, protected: true },
      ],
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "",
      deleteRule: "",
    })
    assert.equal(collection.fields.find((f) => f.name === "secret").protected, true)
    assert.equal(collection.fields.find((f) => f.name === "avatar").maxSize, 4096)
  })

  await step("SDK FormData create uploads single, multiple and protected files", async () => {
    const form = new FormData()
    form.append("title", "With files")
    form.append("avatar", new File(["hello file"], "hello.txt", { type: "text/plain" }))
    form.append("gallery", new File(["one"], "one.txt", { type: "text/plain" }))
    form.append("gallery", new File(["two"], "two.txt", { type: "text/plain" }))
    form.append("secret", new File(["top secret"], "secret.txt", { type: "text/plain" }))
    record = await filesService.create(form)
    assert.equal(record.title, "With files")
    assert.ok(record.avatar.endsWith("_hello.txt"))
    assert.equal(record.gallery.length, 2)
    assert.ok(record.secret.endsWith("_secret.txt"))
  })

  await step("pb.files.getURL downloads public and protected files", async () => {
    const avatarUrl = adminPb.files.getURL(record, record.avatar)
    const avatarRes = await fetch(avatarUrl)
    assert.equal(avatarRes.status, 200)
    assert.equal(await avatarRes.text(), "hello file")
    assert.equal(avatarRes.headers.get("content-type"), "text/plain")

    const galleryUrl = adminPb.files.getURL(record, record.gallery[1])
    const galleryRes = await fetch(galleryUrl)
    assert.equal(galleryRes.status, 200)
    assert.equal(await galleryRes.text(), "two")

    const secretUrl = adminPb.files.getURL(record, record.secret)
    const noToken = await fetch(secretUrl)
    assert.equal(noToken.status, 200)
    assert.equal(await noToken.text(), "top secret")

    const fileToken = await adminPb.files.getToken()
    assert.equal(typeof fileToken, "string")
    const withToken = await fetch(
      adminPb.files.getURL(record, record.secret, { token: fileToken }),
    )
    assert.equal(withToken.status, 200)
    assert.equal(await withToken.text(), "top secret")
  })

  await step("SDK FormData update replaces and appends files", async () => {
    const oldAvatar = record.avatar
    const replacement = new FormData()
    replacement.append(
      "avatar",
      new File(["new avatar"], "new.txt", { type: "text/plain" }),
    )
    record = await filesService.update(record.id, replacement)
    assert.notEqual(record.avatar, oldAvatar)
    assert.equal((await fetch(adminPb.files.getURL(record, oldAvatar))).status, 404)
    const newRes = await fetch(adminPb.files.getURL(record, record.avatar))
    assert.equal(newRes.status, 200)
    assert.equal(await newRes.text(), "new avatar")

    const append = new FormData()
    append.append(
      "gallery+",
      new File(["three"], "three.txt", { type: "text/plain" }),
    )
    record = await filesService.update(record.id, append)
    assert.equal(record.gallery.length, 3)
    const appendedRes = await fetch(adminPb.files.getURL(record, record.gallery[2]))
    assert.equal(appendedRes.status, 200)
    assert.equal(await appendedRes.text(), "three")
  })

  await step("SDK FormData subtract removes a file and its object", async () => {
    const removed = record.gallery[0]
    const subtract = new FormData()
    subtract.append("gallery-", removed)
    record = await filesService.update(record.id, subtract)
    assert.equal(record.gallery.length, 2)
    assert.ok(!record.gallery.includes(removed))
    const removedRes = await fetch(adminPb.files.getURL(record, removed))
    assert.equal(removedRes.status, 404)
  })

  await step("SDK update rejects invalid file uploads", async () => {
    const invalid = new FormData()
    invalid.append(
      "avatar",
      new File(["%PDF-1.4 not allowed"], "bad.pdf", { type: "application/pdf" }),
    )
    await assert.rejects(filesService.update(record.id, invalid), isClientError(400))
  })

  await step("SDK delete removes record files", async () => {
    const avatar = record.avatar
    await filesService.delete(record.id)
    const deletedRes = await fetch(adminPb.files.getURL(record, avatar))
    assert.equal(deletedRes.status, 404)
    const guest = client(baseUrl)
    await assert.rejects(
      guest
        .collection("sdk_files")
        .getOne(record.id),
      isClientError(404),
    )
  })
}
