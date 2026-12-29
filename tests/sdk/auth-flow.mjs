import { assert, client, isClientError, step } from "./harness.mjs"

export async function runAuthFlow(adminPb, baseUrl) {
  let signedUp

  await step("auth collection creation injects system fields and auth defaults", async () => {
    const usersCollection = await adminPb.collections.create({
      name: "sdk_users",
      type: "auth",
      fields: [{ name: "name", type: "text" }],
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "id = @request.auth.id",
      deleteRule: "id = @request.auth.id",
    })
    const names = usersCollection.fields.map((f) => f.name)
    for (const required of ["id", "password", "tokenKey", "email", "emailVisibility", "verified", "name"]) {
      assert.ok(names.includes(required), `missing system field ${required}`)
    }
    assert.equal(usersCollection.passwordAuth.enabled, true)
    assert.equal(usersCollection.passwordAuth.identityFields[0], "email")
    assert.ok(usersCollection.authToken.secret.length >= 30)
    assert.ok(usersCollection.authToken.duration > 0)
    assert.equal(usersCollection.authRule, "")
  })

  const userPb = client(baseUrl)

  await step("auth records.create signs up a user without leaking secrets", async () => {
    signedUp = await userPb
      .collection("sdk_users")
      .create({
        email: "sdk-user@example.com",
        password: "sdk-user-password",
        passwordConfirm: "sdk-user-password",
        name: "SDK User",
      })
    assert.match(signedUp.id, /^[a-z0-9]{15}$/)
    assert.equal(signedUp.name, "SDK User")
    assert.equal(signedUp.password, undefined)
    assert.equal(signedUp.tokenKey, undefined)
  })

  await step("authWithPassword logs the user in", async () => {
    const auth = await userPb
      .collection("sdk_users")
      .authWithPassword("sdk-user@example.com", "sdk-user-password")
    assert.ok(auth.token)
    assert.equal(auth.record.email, "sdk-user@example.com")
    assert.equal(auth.record.password, undefined)
    assert.equal(auth.record.tokenKey, undefined)
    assert.equal(userPb.authStore.isValid, true)
    assert.equal(userPb.authStore.record.email, "sdk-user@example.com")
  })

  await step("authWithPassword rejects a wrong password with 400", async () => {
    const other = client(baseUrl)
    await assert.rejects(
      other
        .collection("sdk_users")
        .authWithPassword("sdk-user@example.com", "wrong-password"),
      isClientError(400, (err) => {
        assert.equal(typeof err.response.data.identity.message, "string")
      }),
    )
  })

  await step("authRefresh returns a new valid session", async () => {
    const refreshed = await userPb
      .collection("sdk_users")
      .authRefresh()
    assert.ok(refreshed.token)
    assert.equal(refreshed.record.email, "sdk-user@example.com")
    assert.equal(userPb.authStore.isValid, true)
  })

  await step("record owner can update via the auth rule", async () => {
    const renamed = await userPb
      .collection("sdk_users")
      .update(signedUp.id, { name: "Renamed User" })
    assert.equal(renamed.name, "Renamed User")
    assert.equal(renamed.email, "sdk-user@example.com")
  })

  await step("guest list hides email while emailVisibility is false", async () => {
    const guest = client(baseUrl)
    const list = await guest
      .collection("sdk_users")
      .getList(1, 10, {
        filter: guest.filter("name = {:name}", { name: "Renamed User" }),
      })
    assert.equal(list.totalItems, 1)
    assert.equal(list.items[0].name, "Renamed User")
    assert.equal(list.items[0].email, undefined)
    assert.equal(list.items[0].password, undefined)
    assert.equal(list.items[0].tokenKey, undefined)
  })

  await step("authStore.clear revokes access and owner delete works", async () => {
    userPb.authStore.clear()
    assert.equal(userPb.authStore.isValid, false)
    await assert.rejects(
      userPb
        .collection("sdk_users")
        .update(signedUp.id, { name: "No Auth" }),
      isClientError(404),
    )

    const again = client(baseUrl)
    await again
      .collection("sdk_users")
      .authWithPassword("sdk-user@example.com", "sdk-user-password")
    await again
      .collection("sdk_users")
      .delete(signedUp.id)
    await assert.rejects(
      again
        .collection("sdk_users")
        .getOne(signedUp.id),
      isClientError(404),
    )
  })
}
