import fs from "node:fs/promises"
import path from "node:path"
import { assert, client, isClientError, step } from "./harness.mjs"

export async function listMails(dir) {
  const names = (await fs.readdir(dir))
    .filter((name) => name.endsWith(".json"))
    .sort()
  return Promise.all(
    names.map(async (name) => {
      const raw = await fs.readFile(path.join(dir, name), "utf8")
      return JSON.parse(raw)
    }),
  )
}

export async function mailSince(dir, before, to) {
  const messages = (await listMails(dir))
    .slice(before)
  const found = messages.find((message) => message.to.includes(to))
  if (!found) {
    throw new Error(`no mail to ${to} in ${JSON.stringify(messages)}`)
  }
  return found
}

export function tokenFromMail(text, prefix) {
  const match = text.match(new RegExp(`^${prefix}: (.+)$`, "m"))
  if (!match) {
    throw new Error(`missing ${prefix} in mail:\n${text}`)
  }
  return match[1].trim()
}

export async function runEmailFlow(adminPb, baseUrl, mailDir) {
  const email = "sdk-email-user@example.com"
  const newEmail = "sdk-email-new@example.com"
  const password = "sdk-email-pass-1"
  const newPassword = "sdk-email-pass-2"
  const users = adminPb.collection("sdk_email_users")
  const guest = client(baseUrl)

  let userId

  await step("email flow creates an auth collection and signs up a user", async () => {
    const created = await adminPb.collections.create({
      name: "sdk_email_users",
      type: "auth",
      fields: [{ name: "name", type: "text" }],
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "id = @request.auth.id",
      deleteRule: "id = @request.auth.id",
    })
    assert.equal(created.type, "auth")

    const user = client(baseUrl)
    const record = await user
      .collection("sdk_email_users")
      .create({
        email,
        password,
        passwordConfirm: password,
        name: "SDK Email User",
      })
    userId = record.id
  })

  await step("requestVerification accepts unknown email without sending mail", async () => {
    const before = (await listMails(mailDir)).length
    const ok = await guest
      .collection("sdk_email_users")
      .requestVerification("sdk-email-missing@example.com")
    assert.equal(ok, true)
    assert.equal((await listMails(mailDir)).length, before)
  })

  await step("requestVerification sends a token and confirmVerification marks the record verified", async () => {
    const before = (await listMails(mailDir)).length
    const ok = await guest
      .collection("sdk_email_users")
      .requestVerification(email)
    assert.equal(ok, true)
    const msg = await mailSince(mailDir, before, email)
    assert.match(msg.subject, /sdk_email_users|email/i)
    const token = tokenFromMail(msg.text, "Verification token")

    const confirmed = await guest
      .collection("sdk_email_users")
      .confirmVerification(token)
    assert.equal(confirmed, true)
    const record = await users.getOne(userId)
    assert.equal(record.verified, true)

    await assert.rejects(
      guest
        .collection("sdk_email_users")
        .confirmVerification(token),
      isClientError(400, (err) => {
        assert.equal(err.response.data.token.code, "validation_invalid_token")
      }),
    )
  })

  await step("requestPasswordReset and confirmPasswordReset replace the password and revoke old sessions", async () => {
    let before = (await listMails(mailDir)).length
    const unknown = await guest
      .collection("sdk_email_users")
      .requestPasswordReset("sdk-email-missing@example.com")
    assert.equal(unknown, true)
    assert.equal((await listMails(mailDir)).length, before)

    before = (await listMails(mailDir)).length
    const requested = await guest
      .collection("sdk_email_users")
      .requestPasswordReset(email)
    assert.equal(requested, true)
    const msg = await mailSince(mailDir, before, email)
    const token = tokenFromMail(msg.text, "Reset token")

    await assert.rejects(
      guest
        .collection("sdk_email_users")
        .confirmPasswordReset(token, newPassword, "different-password"),
      isClientError(400),
    )
    const confirmed = await guest
      .collection("sdk_email_users")
      .confirmPasswordReset(token, newPassword, newPassword)
    assert.equal(confirmed, true)

    await assert.rejects(
      guest
        .collection("sdk_email_users")
        .authWithPassword(email, password),
      isClientError(400),
    )
    await assert.rejects(
      guest
        .collection("sdk_email_users")
        .confirmPasswordReset(token, password, password),
      isClientError(400),
    )
  })

  let authPb

  await step("requestEmailChange sends a token to the new email and confirmEmailChange logs the old session out", async () => {
    authPb = client(baseUrl)
    await authPb
      .collection("sdk_email_users")
      .authWithPassword(email, newPassword)

    await assert.rejects(
      guest
        .collection("sdk_email_users")
        .requestEmailChange(newEmail),
      isClientError(403),
    )

    const before = (await listMails(mailDir)).length
    const requested = await authPb
      .collection("sdk_email_users")
      .requestEmailChange(newEmail)
    assert.equal(requested, true)
    const msg = await mailSince(mailDir, before, newEmail)
    assert.ok(msg.text.includes(newEmail))
    const token = tokenFromMail(msg.text, "Confirmation token")

    await assert.rejects(
      guest
        .collection("sdk_email_users")
        .confirmEmailChange(token, "wrong-password"),
      isClientError(400),
    )
    const confirmed = await guest
      .collection("sdk_email_users")
      .confirmEmailChange(token, newPassword)
    assert.equal(confirmed, true)

    await assert.rejects(
      authPb
        .collection("sdk_email_users")
        .authRefresh(),
      isClientError(404),
    )
    await assert.rejects(
      guest
        .collection("sdk_email_users")
        .authWithPassword(email, newPassword),
      isClientError(400),
    )
    const newLogin = client(baseUrl)
    await newLogin
      .collection("sdk_email_users")
      .authWithPassword(newEmail, newPassword)
    const record = await users.getOne(userId)
    assert.equal(record.email, newEmail)
    assert.equal(record.verified, true)

    await assert.rejects(
      guest
        .collection("sdk_email_users")
        .confirmEmailChange(token, newPassword),
      isClientError(400),
    )
  })
}
