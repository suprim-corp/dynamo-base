# ADR 0001: Embedded Vue admin UI

## Status

Accepted (issue #9, foundation, collection builder, record browser and
operations slices).

## Context

DynamoBase needs a production-grade browser admin without distorting the
PocketBase-compatible REST API. The binary is deployed as a single Go process,
so the admin must ship with it rather than depend on a separate frontend
service. The UI must work under the existing strict HTTP security headers and
must not expose secrets or introduce an open redirect through post-login
navigation.

## Decision

- **Framework:** Vue 3 with TypeScript, built by Vite. Components use the
  Composition API and `vue-router` in history mode with `base: "/_/"`.
- **Packaging:** the production bundle is written to `internal/adminui/dist/`
  and embedded using `go:embed all:dist`. The built files are committed so a
  clean checkout builds a self-contained binary with `go build`.
- **Routing:** the Go server registers `GET /_/` for the SPA handler and
  redirects `/` (`302`) and `/_` (`301`) to `/_/`. Unknown paths under `/_/`
  without a file extension fall back to `index.html`; missing assets and paths
  with extensions return 404. `/_/` is not PocketBase's admin bundle.
- **Caching:** `index.html` is served with `Cache-Control: no-cache` plus an
  `ETag`; hashed files under `assets/` use
  `Cache-Control: public, max-age=31536000, immutable`. `http.ServeContent`
  provides conditional requests and range support.
- **Security headers:** the admin handler replaces the API CSP for its own
  responses with `default-src 'none'; script-src 'self'; style-src 'self';
  img-src 'self' data: blob:; font-src 'self'; connect-src 'self';
  manifest-src 'self'; base-uri 'none'; form-action 'self';
  frame-ancestors 'none'`. The production build contains no inline scripts or
  styles, and `/api/*` keeps the stricter `default-src 'none'` policy.
- **Sessions:** sign-in posts to
  `/api/collections/_superusers/auth-with-password`. The JWT and superuser
  record are stored in `localStorage` under `dynamobase_admin_auth`; expiry is
  read from the JWT `exp` claim, a timer signs out at expiry, and reload
  validates/rotates the session through
  `/api/collections/_superusers/auth-refresh`. Stored tokens that look locally
  expired are still offered for refresh (the backend accepts refreshable expired
  tokens to tolerate client clock skew); auth rejections (`400`, `401`, `403`,
  `404`) clear the session, while transient refresh failures keep the stored
  token for a later retry. The restore path only writes a successful or
  locally-valid session into reactive state after refresh settles, so an
  expired-stored-token retry is not cancelled by the expiry timer. Any API
  `401` or `403` clears the session and redirects to login. Logout is
  client-side because superuser tokens are stateless JWT credentials.
- **MFA:** when password auth returns `401 {"mfaId": ...}`, the login view
  switches to a second-factor step driven by `/auth-methods`. It supports TOTP
  (`/auth-with-totp`) and emailed OTP (`/request-otp` then `/auth-with-otp`,
  with resend), shows only the methods the server reports as enabled, and
  returns to password sign-in when the challenge is cancelled or expires.
- **Redirects:** post-login navigation only accepts same-origin internal paths;
  protocol-relative, backslash, control-character and external URLs fall back
  to `/`.
- **Collection builder:** `/collections` lists collections with client-side
  search and type filtering; create/edit views use the shared field builder
  and API-rules editor. Edits send the full schema (including unchanged system
  fields) in `PATCH /api/collections/{id}`, while creates and duplicates send
  only user fields so the server injects system fields. Duplicating strips
  system fields and server field IDs, and sanitises names starting with `_`.
  Rule editors expose three explicit access modes per rule: superusers only
  (`null`), non-empty filter expression (string), or public (`""`). Switching
  modes preserves the typed expression, and switching to expression mode
  without an expression is a validation error rather than an implicit public
  rule. System field names (`id` for base; `id`, `password`, `tokenKey`,
  `email`, `emailVisibility`, `verified` for auth) are reserved on create and
  edit, `_superusers` cannot be created as a new collection, and select fields
  require at least one option. System collections are read-only for
  name/type and cannot be deleted or truncated from the UI. Delete/truncate
  and destructive schema saves (removed/renamed fields or changed field types)
  require confirmation naming the affected fields; cancelling aborts the save.
  Server validation errors map to the
  originating input/section; dirty forms
  block route changes and `beforeunload`; the confirmation dialog traps focus
  and restores it to the trigger on close.
- **Record browser and editor:** `/collections/:collection/records` lists
  records with search over text-like fields, an optional filter expression,
  a visual field/operator/value condition builder that appends to it, sort and
  per-page controls, selectable columns, page selection with bulk
  delete, and explicit loading/empty/error states. Cursor mode is the default;
  the server rejects cursor mode for sorts that are not index-ordered, so the
  client falls back to offset pagination on the cursor validation error.
  Realtime uses `EventSource` plus the authenticated `POST /api/realtime`
  subscribe handshake and refreshes the active page (debounced) while paused or
  closed streams do nothing. `/collections/:collection/records/new` and
  `/collections/:collection/records/:id` render field inputs from the schema:
  null/empty values are converted to typed JSON or multipart fields, files
  upload with `field`/`field+`/`field-` modifiers, protected previews use
  `/api/files/token`, and server field errors map to inputs. Relation pickers
  search the target collection and reuse `expand` labels when present. The
  editor keeps dirty forms on remote update events with a reload notice, and
  disables saving after a remote delete. New-record saves replace the route
  with the created record URL; delete and dirty-route guards use the same
  confirmation dialog and native confirm guard as collection editing.
- **Tests:** Vitest + `@vue/test-utils` cover the API client, auth store and
  MFA helpers, redirect sanitizer, router guards, login/MFA, overview,
  collection list/editor/field-builder views, rule-mode validation, destructive
  save confirmation and dialog focus handling. Record view/component tests cover
  cursor/offset pagination, search/filter/sort, column selection, bulk/single
  delete confirmations, realtime refresh/pause, typed JSON/multipart form
  payloads, relation picking/expand labels, file upload/remove/protected token
  handling, password/validation behavior, unsaved guards and realtime editor
  notices. Operations tests cover the settings patch diff and server error
  mapping, log filters, cursor paging and empty-page following, backup status
  rendering (including the unsupported-endpoint state), the realtime monitor
  subscribe/pause/clear flow and the auth options editor (no client secret in
  any payload). Go tests cover the embedded handler, SPA fallback, cache headers,
  ETag handling, method restrictions, traversal rejection, multipart clearing
  semantics and coexistence with API CSP headers.

## Alternatives considered

| Option                                   | Tradeoff                                                                                                         |
|------------------------------------------|------------------------------------------------------------------------------------------------------------------|
| Svelte 5 + Vite                          | Smaller runtime, but the team chose Vue; either works with the same embedding model.                             |
| React + Vite                             | Larger runtime and more dependencies for the same admin surface.                                                 |
| Separate frontend on a CDN               | Independent releases, but adds CORS/CSP and deployment infrastructure and breaks the single-binary deployment.   |
| Reuse PocketBase's prebuilt admin bundle | Bundled UI expects PocketBase-only endpoints and internal APIs; incompatible with DynamoBase's DynamoDB backend. |

## Consequences

- `go build` and `go test` work without Node/Bun installed because `dist/` is
  committed; rebuilding the UI requires Bun (or npm) and `frontend/` sources.
- The repository carries generated assets (currently about 235 KB) that must be
  refreshed when `frontend/` changes.
- Storing the bearer token in `localStorage` is consistent with PocketBase's
  admin, but means XSS would expose the token; the strict CSP and escaped
  Vue interpolation are the primary mitigations.
- Admin screens must not be added as placeholders: every screen talks to a real
  API. Restore is deliberately absent from the backups screen because the
  server only exposes metadata; restore stays an AWS-side operation.
- Authentication options never carry secret values. OAuth2 providers reference
  an environment variable name (`clientSecretEnv`) and the UI has no field for a
  raw secret.
