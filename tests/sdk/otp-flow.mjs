import { assert, client, isClientError, step } from "./harness.mjs"
import { listMails, mailSince, tokenFromMail } from "./email-flow.mjs"

export async function runOTPFlow(adminPb, baseUrl, mailDir) {
  const email = "sdk-otp-user@example.com"
  const mfaEmail = "sdk-otp-mfa-user@example.com"
  const password = "sdk-otp-pass-1"
  const guest = client(baseUrl)

  await step("otp flow creates an auth collection with OTP enabled", async () => {
    const created = await adminPb.collections.create({
      name: "sdk_otp_users",
      type: "auth",
      fields: [{ name: "name", type: "text" }],
      otp: { enabled: true, duration: 180, length: 8 },
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "id = @request.auth.id",
      deleteRule: "id = @request.auth.id",
    })
    assert.equal(created.otp.enabled, true)
    await guest
      .collection("sdk_otp_users")
      .create({
        email,
        password,
        passwordConfirm: password,
        name: "SDK OTP User",
      })
  })

  await step("listAuthMethods reports OTP and MFA configuration", async () => {
    const methods = await guest
      .collection("sdk_otp_users")
      .listAuthMethods()
    assert.equal(methods.otp.enabled, true)
    assert.equal(methods.otp.duration, 180)
    assert.equal(methods.mfa.enabled, false)
    assert.equal(methods.password.enabled, true)
  })

  await step("requestOTP sends a code and authWithOTP rejects then accepts it", async () => {
    const before = (await listMails(mailDir)).length
    const requested = await guest
      .collection("sdk_otp_users")
      .requestOTP(email)
    assert.ok(requested.otpId)
    const msg = await mailSince(mailDir, before, email)
    const code = tokenFromMail(msg.text, "One-time password")
    assert.match(code, /^\d{8}$/)

    const replayPb = client(baseUrl)
    await assert.rejects(
      replayPb
        .collection("sdk_otp_users")
        .authWithOTP(requested.otpId, "00000000"),
      isClientError(400),
    )
    const authData = await replayPb
      .collection("sdk_otp_users")
      .authWithOTP(requested.otpId, code)
    assert.ok(authData.token)
    assert.equal(authData.record.email, email)
    assert.equal(replayPb.authStore.isValid, true)

    await assert.rejects(
      client(baseUrl)
        .collection("sdk_otp_users")
        .authWithOTP(requested.otpId, code),
      isClientError(400),
    )
  })

  await step("password MFA challenge completes with OTP and query mfaId", async () => {
    const updated = await adminPb.collections.update("sdk_otp_users", {
      mfa: { enabled: true, duration: 600, rule: "" },
    })
    assert.equal(updated.mfa.enabled, true)
    await guest
      .collection("sdk_otp_users")
      .create({
        email: mfaEmail,
        password,
        passwordConfirm: password,
        name: "SDK OTP MFA User",
      })

    const mfaLogin = client(baseUrl)
    let mfaId
    await assert.rejects(
      mfaLogin
        .collection("sdk_otp_users")
        .authWithPassword(mfaEmail, password),
      isClientError(401, (err) => {
        mfaId = err.response.mfaId
        assert.ok(mfaId)
      }),
    )

    const before = (await listMails(mailDir)).length
    const requested = await client(baseUrl)
      .collection("sdk_otp_users")
      .requestOTP(mfaEmail)
    const msg = await mailSince(mailDir, before, mfaEmail)
    const code = tokenFromMail(msg.text, "One-time password")
    const authData = await mfaLogin
      .collection("sdk_otp_users")
      .authWithOTP(requested.otpId, code, { mfaId })
    assert.ok(authData.token)
    assert.equal(authData.record.email, mfaEmail)
    assert.equal(mfaLogin.authStore.isValid, true)
  })
}
