import { assert, client, step } from "./harness.mjs"

export async function runOAuth2Flow(adminPb, baseUrl) {
  const mockUrl = process.env.POCKETBASE_OAUTH2_MOCK_URL
  if (!mockUrl) {
    throw new Error("POCKETBASE_OAUTH2_MOCK_URL is required")
  }

  await step("collections.create stores OAuth2 providers without client secrets", async () => {
    const col = await adminPb.collections.create({
      name: "sdk_oauth_users",
      type: "auth",
      fields: [{ name: "name", type: "text" }],
      oauth2: {
        enabled: true,
        mappedFields: { name: "name" },
        providers: [
          {
            name: "mock",
            displayName: "Mock",
            clientId: "mock-client",
            clientSecretEnv: "POCKETBASE_OAUTH2_MOCK_SECRET",
            authURL: `${mockUrl}/oauth/authorize`,
            tokenURL: `${mockUrl}/oauth/token`,
            userInfoURL: `${mockUrl}/oauth/userinfo`,
            scopes: ["openid", "email"],
          },
        ],
      },
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "",
      deleteRule: "",
    })
    assert.equal(col.oauth2.enabled, true)
    assert.equal(col.oauth2.providers[0].clientSecretEnv, "POCKETBASE_OAUTH2_MOCK_SECRET")
    assert.equal(col.oauth2.providers[0].clientSecret, undefined)
  })

  const userPb = client(baseUrl)
  let firstRecord

  await step("auth-methods exposes OAuth2 authorization URL and PKCE metadata", async () => {
    const methods = await userPb
      .collection("sdk_oauth_users")
      .listAuthMethods()
    assert.equal(methods.oauth2.enabled, true)
    const provider = methods.oauth2.providers.find((item) => item.name === "mock")
    assert.ok(provider)
    assert.ok(provider.authURL.includes("code_challenge="))
    assert.ok(provider.authURL.endsWith("redirect_uri="))
    assert.equal(provider.codeChallengeMethod, "S256")
    assert.equal(provider.clientSecret, undefined)
  })

  await step("authWithOAuth2 completes the realtime redirect and code exchange", async () => {
    const auth = await userPb
      .collection("sdk_oauth_users")
      .authWithOAuth2({
        provider: "mock",
        createData: { name: "SDK OAuth" },
        urlCallback: async (url) => {
          const response = await fetch(url)
          const text = await response.text()
          assert.equal(response.status, 200)
          assert.ok(text.includes("Auth completed"))
        },
      })
    firstRecord = auth.record
    assert.ok(auth.token)
    assert.equal(firstRecord.email, "mock@example.com")
    assert.equal(firstRecord.name, "SDK OAuth")
    assert.equal(firstRecord.verified, true)
    assert.equal(firstRecord.password, undefined)
    assert.equal(auth.meta.isNew, true)
    assert.equal(auth.meta.provider, "mock")
    assert.equal(userPb.authStore.isValid, true)
  })

  await step("second authWithOAuth2 reuses the linked auth record", async () => {
    const other = client(baseUrl)
    const auth = await other
      .collection("sdk_oauth_users")
      .authWithOAuth2({
        provider: "mock",
        urlCallback: async (url) => {
          const response = await fetch(url)
          await response.text()
          assert.equal(response.status, 200)
        },
      })
    assert.equal(auth.record.id, firstRecord.id)
    assert.equal(auth.meta.isNew, false)
  })
}
