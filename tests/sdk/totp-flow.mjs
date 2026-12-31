import crypto from "node:crypto"
import { assert, client, isClientError, step } from "./harness.mjs"

const base32Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"

function base32Decode(value) {
  let bits = ""
  for (const char of value.toUpperCase()) {
    const index = base32Alphabet.indexOf(char)
    if (index < 0) {
      throw new Error(`invalid base32 character ${char}`)
    }
    bits += index
      .toString(2)
      .padStart(5, "0")
  }
  const bytes = []
  for (let i = 0; i + 8 <= bits.length; i += 8) {
    bytes.push(parseInt(bits.slice(i, i + 8), 2))
  }
  return Buffer.from(bytes)
}

function totpCode(secret, timestampMs) {
  const counter = BigInt(Math.floor(timestampMs / 1000 / 30))
  const buf = Buffer.alloc(8)
  buf.writeBigUInt64BE(counter)
  const digest = crypto
    .createHmac("sha1", base32Decode(secret))
    .update(buf)
    .digest()
  const offset = digest[digest.length - 1] & 0x0f
  const value = ((digest[offset] & 0x7f) << 24) |
    ((digest[offset + 1] & 0xff) << 16) |
    ((digest[offset + 2] & 0xff) << 8) |
    (digest[offset + 3] & 0xff)
  return String(value % 1000000)
    .padStart(6, "0")
}

async function postJSON(baseUrl, path, token, body) {
  const headers = { "Content-Type": "application/json" }
  if (token) {
    headers.Authorization = token
  }
  const response = await fetch(baseUrl + path, {
    method: "POST",
    headers,
    body: JSON.stringify(body),
  })
  let data = {}
  if (response.status !== 204) {
    data = await response.json()
  }
  return { status: response.status, data }
}

export async function runTOTPFlow(adminPb, baseUrl) {
  const email = "sdk-totp-user@example.com"
  const password = "sdk-totp-pass-1"
  const guest = client(baseUrl)
  let enrolledSecret

  await step("TOTP enrollment returns a provisioning secret and requires re-authentication", async () => {
    await adminPb.collections.create({
      name: "sdk_totp_users",
      type: "auth",
      fields: [{ name: "name", type: "text" }],
      otp: { enabled: true, duration: 180, length: 8 },
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "id = @request.auth.id",
      deleteRule: "id = @request.auth.id",
    })
    await guest
      .collection("sdk_totp_users")
      .create({
        email,
        password,
        passwordConfirm: password,
        name: "SDK TOTP User",
      })
    const userPb = client(baseUrl)
    await userPb
      .collection("sdk_totp_users")
      .authWithPassword(email, password)
    const token = userPb.authStore.token

    const enrolled = await postJSON(
      baseUrl,
      "/api/collections/sdk_totp_users/totp-enroll",
      token,
      { password },
    )
    assert.equal(enrolled.status, 200)
    assert.ok(enrolled.data.secret)
    assert.ok(enrolled.data.otpauthUrl.startsWith("otpauth://totp/"))

    const confirmed = await postJSON(
      baseUrl,
      "/api/collections/sdk_totp_users/totp-confirm",
      token,
      { code: totpCode(enrolled.data.secret, Date.now()) },
    )
    assert.equal(confirmed.status, 204)

    const oldToken = await postJSON(
      baseUrl,
      "/api/collections/sdk_totp_users/totp-disable",
      token,
      { password },
    )
    assert.equal(oldToken.status, 403)
    enrolledSecret = enrolled.data.secret
  })

  await step("TOTP MFA completes a password challenge and blocks code replay", async () => {
    const secret = enrolledSecret
    const updated = await adminPb.collections.update("sdk_totp_users", {
      mfa: { enabled: true, duration: 600, rule: "" },
    })
    assert.equal(updated.mfa.enabled, true)

    const mfaPb = client(baseUrl)
    let mfaId
    await assert.rejects(
      mfaPb
        .collection("sdk_totp_users")
        .authWithPassword(email, password),
      isClientError(401, (err) => {
        mfaId = err.response.mfaId
        assert.ok(mfaId)
      }),
    )
    const code = totpCode(secret, Date.now() + 30000)
    const verified = await postJSON(
      baseUrl,
      "/api/collections/sdk_totp_users/auth-with-totp",
      "",
      { mfaId, code },
    )
    assert.equal(verified.status, 200)
    assert.ok(verified.data.token)
    assert.equal(verified.data.record.email, email)

    let replayMfaId
    await assert.rejects(
      client(baseUrl)
        .collection("sdk_totp_users")
        .authWithPassword(email, password),
      isClientError(401, (err) => {
        replayMfaId = err.response.mfaId
        assert.ok(replayMfaId)
      }),
    )
    const replayed = await postJSON(
      baseUrl,
      "/api/collections/sdk_totp_users/auth-with-totp",
      "",
      { mfaId: replayMfaId, code },
    )
    assert.equal(replayed.status, 400)

    const disabled = await postJSON(
      baseUrl,
      "/api/collections/sdk_totp_users/totp-disable",
      verified.data.token,
      { password },
    )
    assert.equal(disabled.status, 204)
  })
}
