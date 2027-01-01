# dynamo-base

A PocketBase-compatible backend API that stores its data in Amazon DynamoDB.

It is a single Go binary exposing the PocketBase REST contract subset for
collections, records, API rules, password auth, superusers, S3 file uploads
and realtime SSE, plus an embedded admin UI served at `/_/`. It uses
PocketBase's `fexpr` filter grammar, JWT claims/signing-key layout, bcrypt
passwords, 15-character IDs, datetime format and search response envelope.

## Why not a PocketBase fork

PocketBase's data layer is SQLite end to end. In the upstream source (~47k LOC
in `core`, ~30k LOC in `apis`):

- 77 files build queries with `dbx` or raw SQL; `core` contains ~198 raw SQL
  statements.
- Every collection is a SQLite table with DDL migrations and generated
  `CREATE TABLE`/`CREATE INDEX` statements.
- Filters are compiled from `fexpr` to SQL `WHERE` expressions
  (`tools/search/filter.go`), including relation joins and `LIKE` subqueries.
- View collections are SQL views; realtime is an in-process SSE broker backed by
  SQLite change notifications.

DynamoDB has no SQL, joins, DDL, views or arbitrary server-side `WHERE`, so
swapping the SQLite driver is not possible. This project reimplements the API
surface in Go on a purpose-built DynamoDB layout instead. It reuses the same
`fexpr` parser and the same PocketBase conventions where they are cheap to keep.

## DynamoDB layout

One table per environment, keys `pk` (HASH) / `sk` (RANGE), GSI `gsi1` on
`gsi1pk`/`gsi1sk`:

| Item                  | pk                                                          | sk                                       | Attributes                                                                                                         |
|-----------------------|-------------------------------------------------------------|------------------------------------------|--------------------------------------------------------------------------------------------------------------------|
| Collection            | `collection#<id>`                                           | `meta`                                   | `data` (collection JSON)                                                                                           |
| Collection name alias | `collection_name#<name>`                                    | `meta`                                   | `id`                                                                                                               |
| Record                | `record#<collectionId>#<recordId>`                          | `data`                                   | `data` (record JSON), `gsi1pk=records#<collectionId>`, `gsi1sk=<created>#<recordId>`                               |
| Eq index entry        | `idxeq#<collectionId>#<gen>#<field>#<hex(encoded value)>`   | `<created>#<recordId>`                   | `rid`                                                                                                              |
| Asc sort index entry  | `idxsort#<collectionId>#<gen>#<field>`                      | `<encoded value>\0\0<created>\0<recordId>` | `rid`                                                                                                              |
| Desc sort index entry | `idxsortd#<collectionId>#<gen>#<field>`                     | `<encoded value>\0\0<inverted tie suffix>` | `rid`                                                                                                              |
| Stream checkpoint     | `stream_checkpoint#<scope>#<shardId>`                       | `meta`                                   | `seq`, `updated`                                                                                                   |

- Collection creation, rename and deletion update metadata and the name alias in
  a single `TransactWriteItems` call with condition expressions for uniqueness.
- Record JSON is stored as a DynamoDB Map, preserving JSON types (numbers as
  `N`, arrays as `L`, objects as `M`, strings as `S`, null as `NULL`).
- Record writes and their index entries are committed in one
  `TransactWriteItems` call. Updates diff old and new entries (removing old
  values, adding new ones); deletes remove the record and all its entries.
- Sort index keys encode values in an order-preserving form (numbers as
  IEEE-754 bit patterns, strings with NUL escaping, missing values first) so
  DynamoDB range queries match filter/sort semantics. The ascending partition
  appends `created` then the record id, so ties come back in creation order.
- The descending partition keeps the same ascending value encoding (so value
  bounds are identical) and inverts the `created`/record-id tie suffix with a
  binary-safe, valid-UTF-8 encoding and terminator. A reverse scan returns
  values descending while ties stay in ascending `created` order, matching the
  stable in-memory sort, including non-ASCII custom record IDs.
- Every generated key is checked against DynamoDB's 2048-byte partition-key and
  1024-byte sort-key limits before a write; values that would exceed them fail
  as validation errors instead of reaching DynamoDB. The compact tie-suffix
  inversion also keeps descending keys within limits for 400-byte indexed
  strings, including NUL-heavy values.
- Index entries carry no `gsi1` attributes; generation cleanup scans base-table
  key prefixes with strong consistency.
- Record values are coerced to the declared field type before encoding, using
  the same rules as filter literals, so legacy values and type changes map to
  the keys queries look up.
- Index entries live in a generation (`indexGen` on the collection, hidden
  from API responses). Record items carry an internal `rev` token used to
  condition index rebuild transactions.
- Collection truncation and deletion scan the base table with strong
  consistency and remove all index generations.
- Listing with no usable index queries `gsi1` ordered by `created` + id.
- The table has DynamoDB Streams enabled with `NEW_AND_OLD_IMAGES`; the
  realtime consumer reads record-level changes and filters out metadata, index
  and checkpoint items.
- `totalItems` comes from the matched records, matching PocketBase's pagination
  envelope (`page`, `perPage`, `totalItems`, `totalPages`); `skipTotal=1`
  returns `-1` totals like PocketBase.
- File binaries live in a private S3 bucket, never in DynamoDB: record file
  fields store stored filenames and objects use
  `collections/<collectionId>/<recordId>/<storedFilename>` keys.

## Declared indexes and query pushdown

Mark scalar fields with `"indexed": true` in a collection schema to create
index entries for them. Supported types: `text`, `email`, `url`, `editor`,
`number`, `bool`, `date`, `select`, and `relation`. Multi-value relation fields
are indexed one value per entry, enabling indexed back-relations. Multi-value
`select`, `file`, `json` and the primary key field cannot be indexed. Up to
15 fields per collection can be indexed; indexed string values are capped at
400 bytes and encoded keys are also checked against DynamoDB's key size limits.

The query planner pushes down at most one index:

- **Sort by an indexed field** (`sort=views`, `sort=-views`): queries that
  field's sort index in order (descending sorts use the descending partition
  scanned backward; value bounds are the same as ascending). Range conditions
  on the same field (`views >= 10 && views < 20`) become sort-key bounds;
  equality conditions use `begins_with`. Records missing the field are
  included (nulls sort first ascending and last descending, matching in-memory
  sorting). Ties within one value are ordered by `created`, then record id, in
  both directions.
- **Equality on an indexed field with the default/`created` sort**: queries the
  eq index partition, ordered by `created`. Empty-string equality is not pushed
  down because PocketBase matches NULL records as `""`.
- **Range on an indexed field with the default/`created` sort**: queries the
  sort index range, then sorts matching records in memory.
- **No usable condition**: falls back to `gsi1` and in-memory filtering/sorting.

String-typed fields (`text`, `email`, `url`, `editor`, `select`, `relation`)
are only
pushed down for equality with non-numeric string literals. PocketBase compares
numeric-looking strings numerically in memory (`"9" < "10"`), which byte-ordered
DynamoDB keys cannot represent consistently with non-numeric strings. Ranges
and sorts on string fields therefore run in memory, and equality with a
numeric-looking literal (`code = "10"`) falls back to scanning. Number, bool
and date fields push down all supported operations.

All API rules and the full filter expression are still evaluated in memory
against candidates, so pushdown only narrows the candidate set and multiple
conditions on different fields stay correct. Filter functions and macros are
not pushed down.

### Cursor pagination

Pass `cursor=` (empty on the first request) to use keyset pagination instead of
`page` offsets:

```bash
curl 'http://127.0.0.1:8090/api/collections/posts/records?sort=views&perPage=2&cursor='
# -> {"page":1,"perPage":2,"totalItems":-1,"totalPages":-1,"items":[...],"nextCursor":"<token>"}
curl 'http://127.0.0.1:8090/api/collections/posts/records?sort=views&perPage=2&cursor=<token>'
```

Cursor mode is available when the query is ordered by an indexed sort or by
`created` (the default); otherwise the API returns a 400 `cursor` validation
error. Cursor responses report `totalItems`/`totalPages` as `-1` and omit
`nextCursor` on the last page. Cursors are opaque DynamoDB keys and are bound
to the query's index partition (using a cursor from a different query returns
400).

### Reindexing

Changing which fields are indexed, or changing the type of an indexed field,
triggers a rebuild into a fresh generation. Existing records are validated
first against the new type-aware encoding; records whose values cannot be
indexed (for example a string longer than 400 bytes or `"abc"` after a change
to `number`) make the schema update fail before it is saved.

While a rebuild runs, the collection keeps a pending build marker: queries fall
back to scanning and record writes update the generation being built. Rebuild
transactions are conditioned on each record's `rev`, so concurrent updates win
or retry against the latest record. Record write transactions also condition on
the collection's active/pending generation and retry against the refreshed
collection when a schema change lands mid-request, so no write can add entries
to a stale generation. On success the collection switches to the new generation
in one write and old generations are cleaned up best-effort. If
the rebuild fails partway, the collection remains pending (queries still scan,
never reading partial indexes) and retrying the same schema update, or running
`dynamo-base reindex <collection>`, starts a fresh generation and completes it:

```bash
go run . reindex posts
```

## Relations and expand

Relation fields (`"type": "relation"`) require `collectionId` (collection id or
name, normalized to the id on save). A single relation (`maxSelect` 1 or
omitted) stores a record id string; a multiple relation (`maxSelect >= 2`)
stores an array of ids. `minSelect` and `maxSelect` are enforced, referenced
records must exist when creating/updating a record, and PocketBase's set
modifiers (`field+`, `+field`, `field-`) are supported for relation fields.
Deleting a collection referenced by a relation field is rejected with 400;
deleting a record cascades to referencing records whose relation has
`cascadeDelete: true`; truncating a collection cascades the same way.

Expand forward relations with `?expand=author,author.org,tags` on record view,
create, update and list endpoints. Nested expands are returned under each
expanded record's own `expand` map, max depth is 6, and a target record is only
expanded when the request actor satisfies its collection's `viewRule` (hidden
fields and auth email follow the normal response presentation rules).
Invalid or non-relation expand paths return 400.

Join filters support forward relation paths and back-relations, for example
`author.name = "Ada"`, `author.org.name = "Acme"`,
`comments_via_post.body = "hello"` and `tags.name ?= "go"`. A back-relation
name is `<sourceCollection>_via_<indexedRelationField>`; the source relation
must be indexed, and each value of a multi-relation field has its own index
entry. The resolver checks `viewRule` and response visibility at every hop.
Expand paths are bounded at depth 6, back-relation results at 1000 records and
cycles are suppressed. Filters and expands use strongly consistent index reads;
filters still evaluate the complete expression in memory after candidate
resolution.

## Realtime

`GET /api/realtime` opens an SSE connection and immediately emits `PB_CONNECT`
with the connection id and `{"clientId":"..."}`. The client then replaces its
subscriptions with `POST /api/realtime`:

```json
{"clientId":"...","subscriptions":["posts/*","posts/<recordId>","<collectionId>/*"]}
```

- Topic syntax matches the PocketBase JS SDK: `<collectionIdOrName>/<recordId or *>`;
  a bare collection key is treated as `*`. Subscription query options are kept
  for event names but not applied to record projection.
- Wildcard (`*`) subscriptions are authorized with `listRule`; record-specific
  subscriptions use `viewRule`. Records missing or hidden by rules are not
  delivered.
- A guest connection may upgrade to an authenticated identity on subscribe;
  switching to a different authenticated identity returns 403. Subscribe
  requests must come from the same IP as the SSE connection.
- Event payloads are `{"action":"create|update|delete","record":{...}}`, with
  hidden fields, `password`/`tokenKey` and `emailVisibility` filtered the same
  way as REST responses. Rotating an auth record's `tokenKey`, deleting an auth
  record, changing an auth collection's secret or deleting the collection
  clears affected connected auth state.

The server runs a DynamoDB Streams consumer and publishes record-level changes
(collection metadata, index entries and checkpoints are ignored). Checkpoints
are stored per consumer scope and shard. The first start for a scope begins at
`LATEST` (no historical replay); restarts resume after the saved sequence
number. Closed historical shards without a checkpoint are skipped. When a
followed parent shard closes, its child starts at the child's starting sequence
so live handoff does not replay history. Expired iterators resume after the
saved checkpoint (or `LATEST` when none); only `TrimmedDataAccessException`
falls back to `TRIM_HORIZON`, including when opening a shard at startup with a
checkpoint older than the retention window. Delivery is at-least-once with a
short in-process event-id dedupe window: a crash between broadcast and
checkpoint save can replay an event.

SSE connections close after 5 minutes idle or 30 minutes regardless of
activity, matching PocketBase, and the SDK reconnects. The stream poll interval
defaults to 500 ms. `GET /api/realtime` cannot carry an Authorization header
from browser `EventSource`; authentication is applied by the POST subscribe
request on the same client id.

## Request flow

1. `Authorization` token is verified with HS256. The signing key is
   `record.tokenKey + collection.authToken.secret`, the same construction as
   PocketBase; changing a password or email rotates `tokenKey` and revokes old tokens.
2. API rules (`listRule`/`viewRule`/`createRule`/`updateRule`/`deleteRule`) and
   client `filter`/`sort` are evaluated with the `fexpr` AST in memory, with
   `@request.auth.*`, `@request.body.*`, `@request.query.*` and `@now`-style
   macros resolved from the request context. `null` rule means superuser only;
   `""` means public.
3. Records are validated against the collection schema (unknown/required
   fields, types, email format, password min length, unique auth email, indexed
   value limits), then written with `TransactWriteItems`: the record item uses
   `attribute_not_exists(pk)` on create and `attribute_exists(pk)` on update,
   alongside its index entries.
4. Responses contain schema fields only; `password`/`tokenKey` never leave the
   server, hidden fields require a superuser, and the auth `email` is gated by
   `emailVisibility` unless the caller owns the record.

## HTTP security and CORS

The HTTP server applies a small middleware chain to every request:

- **CORS**: same-origin requests (matching scheme, host and port) are always
  allowed. Additional browser origins must be listed in `DYNAMO_BASE_CORS_ORIGINS` (comma-separated exact
  `scheme://host[:port]` values). Requests with an `Origin` not on the list (or
  not same-origin) receive `403`. Preflight `OPTIONS` requests return `204` for
  the allowed methods `GET`, `HEAD`, `POST`, `PATCH`, `DELETE`, `OPTIONS` and
  allowed headers `Accept`, `Authorization`, `Cache-Control`, `Content-Type`,
  `Pragma`, `Range`, `X-Requested-With`; preflight cache is 600 seconds. SSE
  responses include the same CORS headers. `*` allows any origin only when
  `DYNAMO_BASE_CORS_ALLOW_CREDENTIALS` is false; credentials mode echoes the
  exact allowed origin and sends `Access-Control-Allow-Credentials: true`. Behind
  a TLS-terminating proxy, add the public `https://...` origin to the allowlist
  because the internal request is seen as HTTP.
- **Security headers**: `X-Content-Type-Options: nosniff`,
  `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`,
  `Permissions-Policy: camera=(), microphone=(), geolocation=()`,
  `Cross-Origin-Opener-Policy: same-origin-allow-popups` and an API CSP
  `default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'`.
  `Strict-Transport-Security` is sent when the request arrives over TLS. JSON
  responses default to `Cache-Control: no-store`.
- **Client IP resolution**: direct peer addresses are used by default. If the
  API runs behind a reverse proxy, list the proxy IPs/CIDRs in
  `DYNAMO_BASE_TRUSTED_PROXIES` (comma-separated); only requests from those
  peers may supply `X-Forwarded-For`/`X-Real-IP` for rate limiting and realtime
  client IP checks. Invalid forwarded values fall back to the direct peer.
- **Request body limit**: JSON bodies are limited to `DYNAMO_BASE_MAX_BODY_BYTES`
  (default 4 MiB); multipart record uploads are limited to
  `DYNAMO_BASE_MAX_UPLOAD_BYTES` (default 64 MiB), and every file part is also
  capped by its field `maxSize`. Declared or streamed overflow returns
  PocketBase-shaped JSON with status `413` before the handler processes the
  request.
- **Server limits**: the HTTP server uses a 10 second read-header timeout, a
  2 minute idle timeout and a 64 KiB maximum header size. SSE connections clear
  the write deadline and close after 5 minutes idle or 30 minutes total.

## Implemented API

| Method           | Path                                               | Notes                                                         |
|------------------|----------------------------------------------------|---------------------------------------------------------------|
| GET              | `/api/health`                                      | health check                                                  |
| GET/PATCH        | `/api/settings`                                    | superuser only; non-secret runtime settings and overrides     |
| GET              | `/api/logs`                                        | superuser only; structured request/error logs, filters and cursor pagination |
| GET              | `/api/backups`                                     | superuser only; live PITR and on-demand backup metadata       |
| GET/POST         | `/api/collections`                                 | superuser only, supports `filter`/`sort`/`page`/`perPage`     |
| GET/PATCH/DELETE | `/api/collections/{idOrName}`                      | superuser only; rename updates alias                          |
| DELETE           | `/api/collections/{idOrName}/truncate`             | superuser only                                                |
| GET/POST         | `/api/collections/{collection}/records`            | rules + `filter`/`sort`/`page`/`perPage`/`skipTotal`/`fields`/`cursor` |
| GET/PATCH/DELETE | `/api/collections/{collection}/records/{id}`       | rules apply; supports `fields` on view/create/update          |
| POST             | `/api/batch`                                       | `pb.createBatch()`; all requests in one DynamoDB transaction (see [Batch requests](#batch-requests)) |
| GET              | `/api/collections/{collection}/auth-methods`       | enabled password/OAuth2/OTP/MFA/TOTP methods and provider info |
| POST             | `/api/collections/{collection}/auth-with-password` | returns `{token, record}` or `401 {mfaId}`                     |
| POST             | `/api/collections/{collection}/auth-with-oauth2`   | exchange `{provider, code, codeVerifier, redirectURL}` server-side |
| GET/POST         | `/api/oauth2-redirect`                             | SDK redirect bridge; forwards code/state to `@oauth2` realtime topic |
| POST             | `/api/collections/{collection}/auth-refresh`       | refreshable tokens (including expired ones)                   |
| POST             | `/api/collections/{collection}/request-verification` | send verification email; always 204 for unknown emails     |
| POST             | `/api/collections/{collection}/confirm-verification` | consume a verification token and set `verified`             |
| POST             | `/api/collections/{collection}/request-password-reset` | send reset email; always 204 for unknown emails           |
| POST             | `/api/collections/{collection}/confirm-password-reset` | consume a reset token and replace the password             |
| POST             | `/api/collections/{collection}/request-email-change` | authenticated record requests confirmation for a new email  |
| POST             | `/api/collections/{collection}/confirm-email-change` | consume an email-change token with the current password    |
| POST             | `/api/collections/{collection}/request-otp`        | send an OTP email; unknown emails get a dummy `otpId`         |
| POST             | `/api/collections/{collection}/auth-with-otp`      | returns `{token, record}` or `401 {mfaId}`; `password` is code |
| POST             | `/api/collections/{collection}/auth-with-totp`     | complete an MFA challenge with `{mfaId, code}`                 |
| POST             | `/api/collections/{collection}/totp-enroll`        | authenticated record starts TOTP enrollment; returns secret/URI |
| POST             | `/api/collections/{collection}/totp-confirm`       | confirm enrollment with `{code}`, rotating `tokenKey`          |
| POST             | `/api/collections/{collection}/totp-disable`       | disable TOTP with current `password`, rotating `tokenKey`      |
| POST             | `/api/collections/_superusers/auth-with-password`  | superuser login                                               |
| GET              | `/api/realtime`                                    | SSE connection; emits `PB_CONNECT` and subscribed events      |
| POST             | `/api/realtime`                                    | update subscriptions for a connected realtime client          |
| POST             | `/api/files/token`                                 | issue a short-lived file token for the authenticated actor    |
| GET              | `/api/files/{collection}/{record}/{filename}`      | stream a record file after viewRule and protected-token checks |

Supported field types in record validation: `text`, `email`, `url`, `editor`,
`number`, `bool`, `date`, `autodate`, `select`, `json`, `relation` (single
value as string or multiple values as arrays; relations validate their target
collection and record ids), `file` (single value as string or multiple values as
array; multipart uploads and private downloads), `password`.
Base and auth collections are supported; view collections are rejected.

Unsupported `fexpr` features return a clear 400 error: functions such as
`geoDistance`/`strftime`, back-relation paths and relation join paths deeper
than one hop.

## Batch requests

`POST /api/batch` accepts the PocketBase SDK batch format (`pb.createBatch()`):
JSON `{"requests": [...]}`, or multipart with the requests in `@jsonPayload`
and files under `requests.N.field`. Each request is a record create (`POST`),
update (`PATCH`), upsert (`PUT .../records`) or delete (`DELETE`).

- **Atomic.** Every record write of the batch, including index entries and
  cascade deletes, is stored in one DynamoDB `TransactWriteItems` call. If any
  request fails, nothing is stored and the response is `400` with
  `data.requests.N.response` holding the failing request's error, like
  PocketBase.
- **Per-request rules.** API rules, validation, relations and unique emails are
  checked for each request with the caller's auth, and each request sees the
  writes of the requests before it (a later request can update a record
  created earlier in the batch).
- **Concurrency.** Records written by the batch are committed with the revision
  they were read with. If another client changes one of them first, the batch
  is replayed up to 3 times, then returns `409`.
- **Limits.** DynamoDB allows 100 write actions and 4 MB per transaction. Each
  collection the batch writes to costs 1 index-state check; each record costs
  1 action plus 1 per index entry it adds or removes (3 per indexed field when
  created), and cascade deletes count too. A batch over the limit is rejected
  with `400` and code `batch_too_large` before anything is written; it is never
  split. `batch.maxRequests` is capped at 99, the most plain records of one
  collection that fit in one transaction.
- **Files.** Uploads go to S3 before the commit and are deleted if the batch
  fails. Deletions of replaced or removed files, auth-token cleanup and
  realtime session updates run only after the commit. If the commit outcome
  is unknown (network error during the call), uploads are kept so a stored
  record never points at a missing file.
- **Settings.** `batch.enabled` is `false` by default, like PocketBase; while
  disabled the endpoint returns `403`. `batch.maxRequests` (default 50),
  `batch.timeout` in seconds (default 3) and `batch.maxBodySize` in bytes
  (default 128 MB) are editable in `PATCH /api/settings` and the admin UI.

## Admin UI

The service embeds a Vue 3 single-page admin app served under `/_/` (`/` and
`/_` redirect to `/_/`). Unauthenticated app routes redirect to `/_/login`.
Sign-in uses `POST /api/collections/_superusers/auth-with-password`. If the
superuser collection has MFA enabled and the server returns an `mfaId`, the
login view switches to a second step supporting TOTP (`/auth-with-totp`) and
emailed OTP (`/request-otp` then `/auth-with-otp`, with resend) based on
`/auth-methods`.
The session is restored and rotated with `auth-refresh` on reload; auth
rejections clear it, transient refresh failures keep the stored token for a
later retry, and expiry follows the JWT `exp`. Any API `401` or `403` clears
the session and returns the browser to login. The session is stored in
`localStorage` under `dynamobase_admin_auth`.

The current build ships:

- superuser sign-in (including MFA second factors), session
  persistence/expiry, logout and guarded routing;
- an overview dashboard fed by `/api/health`, `/api/settings` and
  `/api/collections`;
- the collection builder: list/search/filter, create, edit, duplicate, delete
  and truncate with confirmations; field builder for every supported field
  type and option (including relation targets, select values, file limits,
  indexed flags and system fields shown read-only); and an API-rules editor
  with an explicit access mode per rule: Superusers only (`null`), Filter
  expression (non-empty string) or Public access (`""`). Changing mode never
  silently grants public access and preserves a typed expression; client
  validation rejects empty expressions and select fields without options.
  Server validation errors map back to the name, fields or rule inputs.
  Saving an update that removes or renames fields, or changes field types,
  asks for confirmation naming the affected fields before persisting.
  Navigating away with unsaved changes also asks for confirmation.
- the record browser: records list for a collection with search across text
  fields, a visual condition builder and PocketBase filter expressions,
  sorting, per-page selection and
  cursor pagination (`cursor`/`nextCursor`) with automatic fallback to
  `page`/`perPage` when the server rejects cursor mode for a sort. Columns are
  selectable per view, rows can be selected for confirmed bulk delete, and
  empty/loading/error states are explicit. Live updates refresh the active
  list through `/api/realtime` (connect, `PB_CONNECT`, authenticated subscribe)
  with a pause/resume control;
- the record editor: forms generated from the collection schema for text,
  email, URL, rich-text HTML, number, boolean, date, single/multi select,
  JSON, single/multi relation, file and password fields. Relations use a
  searchable picker with expand previews; files support upload, download,
  removal/restore and protected-file tokens; passwords stay blank on edit
  unless replaced and are sent with `passwordConfirm`; JSON/number/date
  inputs are converted to typed API values. Server validation errors map back
  to field controls, deletes require confirmation, dirty navigation asks for
  confirmation, and realtime updates reload clean forms automatically while
  preserving dirty edits behind an explicit reload notice. New records
  redirect to their generated record URL.

- the operations screens, all backed by the real APIs and restricted to
  superusers:
  - **Settings** (`/_/settings`): grouped form for application name/URL, CORS
    origins, request limits, log retention and auth throttling. Only changed
    fields are sent as a `PATCH`, client validation mirrors the server ranges,
    server field errors map back to inputs, and integration status (mail,
    file storage, OTP, TOTP) is read-only. Secrets are never rendered or
    accepted; they stay in environment variables.
  - **Logs** (`/_/logs`): level and time-range filters, cursor pagination and a
    detail panel. Entries are rendered as plain text. Because the server caps
    the DynamoDB work per request, a page can be empty while older entries
    remain; the UI follows the cursor through empty pages (bounded) before
    showing an empty state.
  - **Backups** (`/_/backups`): DynamoDB point-in-time-recovery state, the
    restorable window, on-demand backup metadata and the AWS-side restore
    guidance. Restore is intentionally not offered in the UI.
  - **Realtime monitor** (`/_/realtime`): subscribe to collection or record
    topics and watch events live, with pause, clear and disconnect.
  - **Authentication options** in the collection editor for auth collections:
    password identity fields, OTP, MFA and OAuth2 providers. Provider client
    secrets are referenced by environment variable name only.

Serving behavior:

- `/_/` and client-side routes such as `/_/collections` or
  `/_/collections/{id}/records/{id}` return `index.html`
  with `Cache-Control: no-cache` and an `ETag`.
- Hashed files under `/_/assets/` use
  `Cache-Control: public, max-age=31536000, immutable`; missing assets, the
  bare `/assets` path and paths with a file extension (including a trailing
  slash) return `404` rather than the SPA shell.
- The admin handler replaces the API CSP with a same-origin policy
  (`script-src 'self'`, `style-src 'self'`, `connect-src 'self'`), keeping
  inline scripts and third-party origins blocked; `/api/*` retains
  `default-src 'none'`.

Vite sources live in `frontend/`, and the production build is committed under
`internal/adminui/dist/` and embedded with `go:embed`, so `go build` produces a
self-contained binary. Rebuild after changing frontend sources:

```bash
cd frontend
bun install
bun run build   # typechecks, builds and refreshes internal/adminui/dist
```

For frontend development, `bun run dev` serves the app at
`http://localhost:5173/_/` and proxies `/api` to `http://127.0.0.1:8090`.
Component and unit tests run with `cd frontend && bun run test`. The
architecture decision is recorded in
[`docs/adr/0001-admin-ui-architecture.md`](docs/adr/0001-admin-ui-architecture.md).

The repository has no automated browser end-to-end suite. Admin UI releases are
checked manually in a real browser against `dynamo-base serve` on DynamoDB Local
with an S3-compatible endpoint for files: sign-in, collection and relation/file
field creation, record create/edit with relation and upload, file download,
expand, realtime events, settings, logs, backups and sign-out. Each screen is
scanned with axe-core (WCAG 2.1 A/AA plus best practices) and checked for
horizontal overflow at 390, 768 and 1280 px widths.

## Files and S3

`file` fields support PocketBase-style options: `maxSelect` (default 1),
`maxSize` (bytes, default 5 MiB), `mimeTypes`, `protected` and `thumbs`
(validated but thumbnail generation is not implemented yet). Stored filenames
are generated by the server as `<random>_<sanitized-original-name>`; clients
cannot submit arbitrary stored filenames, and plain filenames are only accepted
on update when they already belong to the record.

Record create/update accept both JSON and `multipart/form-data`. Multipart
parts with filenames upload to S3; text parts map to record fields with normal
schema coercion. File fields support `field` (replace or combine listed
existing names), `field+` append, `+field` prepend and `field-` subtract
modifiers. The server validates file count, per-file size, MIME sniffed from
content and schema options, uploads objects before writing DynamoDB, deletes
newly uploaded objects if the record write fails, and deletes objects replaced
or removed by a successful update. Removing, renaming or retyping a file field
cleans up its objects during the collection update, and record deletion, cascade
deletion, truncation and collection deletion remove their file objects
best-effort (collection deletion sweeps the whole
`collections/<collectionId>/` prefix).

`GET /api/files/{collection}/{record}/{filename}` streams the object with its
stored `Content-Type`, `Content-Length`, `ETag` and a `Content-Disposition`
(`inline` by default, `attachment` when `?download=1` is sent). Non-protected
file fields follow PocketBase semantics and are publicly accessible by their
generated URL. Set `"protected": true` on a file field to apply the collection
`viewRule`: `viewRule` is evaluated against the actor carried by a `?token=...`
file token (or as a guest when no valid token is supplied). A public
`viewRule: ""` therefore allows guest downloads, while `viewRule: null` or an
auth rule requires a valid file token; authenticated clients get one from
`POST /api/files/token` (PocketBase JS SDK: `pb.files.getToken()`). File tokens
are short-lived (1 hour), signed with the auth collection signing key and
become invalid when the auth record's `tokenKey` rotates. Non-protected fields
ignore query tokens and are served without requiring a file token, matching
PocketBase's public-by-random-name behavior.

Set `DYNAMO_BASE_FILES_BUCKET` to a private bucket to enable storage; when it
is empty uploads fail with `503` and existing file metadata is still stored.
Set `DYNAMO_BASE_FILES_ENDPOINT` for MinIO/LocalStack. The bucket policy must
stay private; the server needs `s3:PutObject`, `s3:GetObject` and `s3:DeleteObject` on the
bucket prefix plus `s3:ListBucket` on the bucket for prefix cleanup. Phase 1
does not implement thumbnails,
presigned uploads, remote file URLs or range requests; multipart parts are
buffered in memory under the upload and field limits.

## Account email flows

Auth collections support email verification, password reset and email change
through the PocketBase SDK-compatible endpoints listed above. Set
`DYNAMO_BASE_MAILER` to `smtp` or `ses` to deliver mail; when it is empty or
`disabled`, request endpoints return `503` and no tokens are created.

Body fields and responses:

| Endpoint | Body | Success |
| --- | --- | --- |
| `request-verification` | `email` | `204`; unknown or already verified email is also `204` without mail |
| `confirm-verification` | `token` | `204`, record `verified` becomes `true` |
| `request-password-reset` | `email` | `204`; unknown email or disabled password auth is also `204` |
| `confirm-password-reset` | `token`, `password`, `passwordConfirm` | `204`; old password stops working and old sessions are revoked |
| `request-email-change` | `newEmail` plus authenticated record | `204`; confirmation mail goes to `newEmail` |
| `confirm-email-change` | `token`, `password` | `204`; email changes, `verified` becomes `true`, old sessions are revoked |

Tokens are opaque `v1.<base64 recordId>.<random>` values. Only their SHA-256
hash is stored in DynamoDB as an `auth_token#<collectionId>#<recordId>#<type>`
item; there is one active token per record and flow, so requesting a new token
supersedes the previous one. Tokens expire after
`DYNAMO_BASE_AUTH_TOKEN_TTL_SECONDS` (default 3 days), are consumed atomically
with a conditional delete, and become invalid when the record's `tokenKey`
rotates or its email changes. Confirm endpoints validate input before consuming
the token and return `400` with `data.token.code = "validation_invalid_token"`
for missing, expired, superseded or reused tokens without revealing whether the
account exists.

Request endpoints are rate-limited per client IP
(`DYNAMO_BASE_AUTH_RATE_LIMIT_PER_MINUTE`, default 20, response `429` with
`Retry-After`) and per email/record resend cooldown
(`DYNAMO_BASE_AUTH_COOLDOWN_SECONDS`, default 60). Verification and password
reset requests return `204` even when mail delivery fails or the email is
unknown; failed delivery removes the token and cooldown so a retry sends again.
Email-change requests are authenticated and return `502` when delivery fails,
also removing the token and cooldown. Mail secrets and tokens are never logged.

Mail drivers:

- **SMTP** (`DYNAMO_BASE_MAILER=smtp`): `DYNAMO_BASE_SMTP_HOST`,
  `DYNAMO_BASE_SMTP_PORT` (default 587), `DYNAMO_BASE_SMTP_USERNAME` /
  `DYNAMO_BASE_SMTP_PASSWORD`, `DYNAMO_BASE_SMTP_FROM`,
  `DYNAMO_BASE_SMTP_TLS` (default `true`; STARTTLS, or implicit TLS on port
  465) and `DYNAMO_BASE_SMTP_TIMEOUT_SECONDS` (default 15).
- **Amazon SES v2** (`DYNAMO_BASE_MAILER=ses`): `DYNAMO_BASE_SES_FROM` must be a
  valid and verified SES sender; `AWS_REGION`/`AWS_DEFAULT_REGION` must be set
  explicitly; static credentials must provide both `AWS_ACCESS_KEY_ID` and
  `AWS_SECRET_ACCESS_KEY`, or credentials can use the AWS SDK default chain;
  `DYNAMO_BASE_SES_ENDPOINT` overrides the endpoint for test environments.

Templates are rendered with `text/template` using safe context: `.App.Name`,
`.App.URL`, `.Collection.ID`, `.Collection.Name`, `.Collection.Type`,
`.Record` (presented auth record without secrets), `.Email`, `.NewEmail`,
`.Token`, `.ActionURL`, `.ExpiresAt`, `.OTP` and `.OTPID`. Default templates
are embedded under `internal/mailer/templates/`;
`DYNAMO_BASE_MAIL_TEMPLATE_DIR` can override any of
`verification.subject.txt`, `verification.text.txt`,
`password_reset.subject.txt`, `password_reset.text.txt`,
`email_change.subject.txt`, `email_change.text.txt`, `otp.subject.txt` and
`otp.text.txt`.
`DYNAMO_BASE_APP_NAME` and `DYNAMO_BASE_APP_URL` control the app context and
default action links (`/verify-email`, `/reset-password`,
`/confirm-email-change` with `?token=`).

## OTP, MFA and TOTP

Auth collections have two auth options with defaults:

- `otp`: `{ enabled: false, duration: 180, length: 8 }`; `duration` is seconds
  (10-86400), `length` is digits (4-10).
- `mfa`: `{ enabled: false, duration: 600, rule: "" }`; `duration` is seconds
  (10-86400) and `rule` is an optional record filter. Enabling MFA requires at
  least two auth methods enabled among password auth, OAuth2 and OTP. TOTP is
  an alternative second factor for records that enroll it.

OTP sign-in:

1. `request-otp` with `{email}` returns `{otpId}`. A numeric code is emailed via
   the configured mailer (default template `otp.subject.txt`/`otp.text.txt`
   with `.OTP` and `.OTPID`). OTP requires `DYNAMO_BASE_AUTH_PEPPER` (32-byte
   base64/hex key) and returns `503` when it is missing. Unknown emails get a
   dummy `otpId` and no mail; mail delivery failure also returns `200` with a
   dummy `otpId` and removes the token. The per-record cooldown returns the
   existing `otpId` while the cooldown is active.
2. `auth-with-otp` with `{otpId, password}` where `password` is the code. Codes
   are stored as keyed HMAC-SHA256 hashes using the pepper, expire after
   `otp.duration`, are consumed atomically, and allow at most
   `DYNAMO_BASE_AUTH_MAX_CHALLENGE_ATTEMPTS` failures (default 5) before the
   challenge is deleted. A successful email OTP matching the record email marks
   `verified=true`. Failed second-factor OTP attempts also count against the
   `mfaId` challenge; an invalid/expired challenge is checked before consuming
   the OTP.
3. When MFA is required, the first factor (`auth-with-password` or
   `auth-with-otp`) returns `401 {"mfaId":"..."}`. Complete the challenge with
   a different method by sending `mfaId` in the body or query:
   - `auth-with-otp` with `{otpId, password, mfaId}`
   - `auth-with-password` with `{identity, password, mfaId}`
   - `auth-with-totp` with `{mfaId, code}`

   Same-method confirmation returns `400 "A different authentication method is
   required."`, expired/reused challenges return `400 "Invalid or expired MFA
   session."`, and challenges are single-use with `mfa.duration` expiry. A new
   first-factor challenge replaces the previous challenge for that record.

TOTP:

- TOTP enrollment is authenticated-record only and requires the current
  `password` for enroll and disable.
- `totp-enroll` returns `{secret, otpauthUrl}` once. The pending secret is
  stored encrypted for 10 minutes; `totp-confirm` with `{code}` verifies a
  6-digit SHA-1 TOTP code in a +/-1 step (30s) window, stores the encrypted
  secret, deletes the pending item and rotates `tokenKey` (revoking existing
  sessions). `totp-disable` removes the secret and rotates `tokenKey` again.
- Secrets are encrypted at rest with AES-256-GCM using the 32-byte key in
  `DYNAMO_BASE_TOTP_KEY` (base64 or hex). Enrollment and MFA verification return
  `503` when the key is not configured. The secret is never stored in the
  record or returned after enrollment.
- TOTP codes are compared in constant time; the successful time step is stored
  as `lastUsedStep` so a code cannot be replayed, including across concurrent
  challenges. Each challenge permits at most `DYNAMO_BASE_AUTH_MAX_CHALLENGE_ATTEMPTS`
  failures.
- TOTP enable/disable rotates `tokenKey` and writes a realtime auth sync event.

## OAuth2

Auth collections can enable OAuth2 providers with the `oauth2` option:

```json
{
  "oauth2": {
    "enabled": true,
    "providers": [
      {
        "name": "google",
        "clientId": "your-client-id",
        "clientSecretEnv": "GOOGLE_OAUTH_CLIENT_SECRET",
        "scopes": ["openid", "email", "profile"],
        "pkce": true
      }
    ],
    "mappedFields": {
      "id": "",
      "name": "name",
      "username": "username",
      "avatarURL": ""
    }
  }
}
```

- Built-in defaults exist for `google`, `github` and `oidc`/`oidc2`/`oidc3`.
  Any other provider name uses the generic OIDC/OAuth2 adapter and requires
  `authURL`, `tokenURL` and `userInfoURL`; all providers can override these
  URLs, `displayName`, `scopes` and `pkce`.
- Client secrets are never stored in the collection. `clientSecretEnv` names
  an environment variable resolved when exchanging a code; a raw
  `clientSecret` field is rejected with a validation error.
- `GET /api/collections/{collection}/auth-methods` returns each enabled
  provider's `name`, `displayName`, `authURL`, signed `state`, PKCE
  `codeVerifier`/`codeChallenge`/`codeChallengeMethod` and no client secret.
- `POST /api/collections/{collection}/auth-with-oauth2` accepts
  `{provider, code, codeVerifier, redirectURL, state?, createData?, mfaId?}` and
  returns `{token, record, meta}` (or `401 {mfaId}` when MFA is required).
  Authorization code exchange and userinfo calls happen server-side. Provider
  failures return generic 400 errors without upstream response bodies, tokens
  or secrets.
- Redirect URLs must be absolute `http(s)://<origin>/api/oauth2-redirect` URLs
  without query/fragment. When `DYNAMO_BASE_OAUTH2_REDIRECT_URLS` is set, only
  exact listed URLs are accepted; otherwise the request origin and configured
  `DYNAMO_BASE_APP_URL` origin are accepted. The redirect page never reflects
  provider errors into HTML.
- The official SDK `authWithOAuth2` realtime flow is supported: the SDK
  subscribes to `@oauth2` on `/api/realtime`, opens the provider URL with
  PKCE, and `GET/POST /api/oauth2-redirect` delivers `{state, code, error}` to
  that realtime client. Delivery requires a matching subscribed client id and
  matching client IP, and the subscription is single-use. The optional signed
  `state` parameter can be sent to `auth-with-oauth2` for direct flows and is
  bound to the collection, provider and PKCE challenge with a 10-minute
  expiry.
- Provider subject links are stored as unique `(collection, provider, subject)`
  mappings using conditional DynamoDB writes. Re-login reuses the linked
  record. A new record is created only if `createRule` allows it, using a
  random unusable password and `verified=true` when the provider asserts a
  verified email. Email-based linking requires a provider-verified email; an
  existing unverified record is safely claimed by resetting its password,
  rotating `tokenKey`, marking it verified and clearing previous OAuth2 links
  before linking.
- `authRule` and MFA are applied through the same `completeAuth` path as other
  login methods. Records created without a provider-verified email are
  rejected with 400.
- Provider adapters extract verified emails only: Google/OIDC require
  `email_verified` truthy; GitHub uses `/user` plus the primary verified entry
  from `/user/emails`. OIDC `email_verified` accepts boolean or string values.

## Operational APIs

- `GET /api/settings` returns effective non-secret runtime settings: `meta`
  (`appName`, `appURL`), `cors` (`allowedOrigins`, `allowCredentials`), `limits`
  (`maxBodyBytes`, `maxUploadBodyBytes`), `logs` (`enabled`, `retentionDays`),
  `auth` (TTL, cooldown, rate limit and challenge attempts), `batch`
  (`enabled`, `maxRequests`, `timeout`, `maxBodySize`) and read-only
  `services` flags for mailer, file storage, OTP and TOTP configuration.
- `PATCH /api/settings` is superuser-only and accepts partial nested objects.
  Unknown fields, read-only `services` and secret-like fields such as
  `clientSecret`, `password` or `credential` are rejected with validation
  errors; secret values must stay in environment variables. Invalid values
  (including wildcard CORS with credentials, zero limits or auth values, and
  non-positive retention) are rejected atomically.
- Environment variables seed defaults; only fields different from defaults are
  persisted as a single DynamoDB settings item with a revision attribute.
  Updates use a transactional settings+audit write with a revision condition
  (CAS) and retry disjoint concurrent updates; conflicting updates return
  `409`. Invalid persisted overrides caused by changed env defaults are ignored
  safely so runtime CORS never uses wildcard plus credentials, and a later
  PATCH rewrites the stored item. Updates apply immediately to CORS preflight,
  request body limits, logging, app email/TOTP metadata and auth policy, and
  other instances reload them after the 5-second cache TTL.
- Structured request logs are emitted as JSON slog lines and queued to a
  bounded 256-entry asynchronous worker drained on `Server.Close()`/shutdown
  with a 3-second total drain budget; a full queue drops the log with a warning
  instead of blocking responses.
  Items use sharded partitions `log#<UTC date>#<level>#<shard>` with TTL
  attribute `expiresAt`. Request logs contain method, path (no query string),
  status, duration, client IP, request id and a sanitized 500 cause; authorization
  headers, cookies, request bodies and query strings are never logged.
  `/api/health` and `/api/logs` requests are not persisted to avoid noise and
  self-recursion. `DYNAMO_BASE_LOGS_ENABLED=false` stops regular request logs;
  settings audit entries are still written. Retention is bounded by
  `logs.retentionDays` (1-365, default 30) through DynamoDB TTL.
- `GET /api/logs` supports `level` (`debug`, `info`, `warn`, `error`), `from`,
  `to` (RFC3339, default last 7 days, maximum span 90 days), `limit` (1-200,
  default 50) and opaque `cursor` pagination, newest first. Level filtering is
  part of the partition key; a request performs at most 64 DynamoDB stream
  queries across day/level/shard partitions, returns a partial page with a
  valid continuation cursor when that budget is reached, and uses a bounded
  batch per stream.
- `GET /api/backups` returns live `DescribeContinuousBackups` and paginated
  `ListBackups` metadata: PITR status, earliest/latest restorable timestamps and
  all on-demand backup summaries. On DynamoDB Local these AWS APIs are
  unavailable and the response reports `supported: false` with an explanatory
  message. The app enables PITR and log TTL during table setup; transitional
  TTL states wait up to one hour, transient PITR post-create errors retry, and
  `AccessDenied` for runtime roles is logged and skipped instead of blocking
  startup. Use `dynamodb:UpdateContinuousBackups`,
  `dynamodb:DescribeContinuousBackups`, `dynamodb:UpdateTimeToLive`,
  `dynamodb:DescribeTimeToLive` and `dynamodb:ListBackups` permissions for the
  runtime role when it owns table initialization. Restore is performed with
  AWS DynamoDB PITR or on-demand backups into a new table, validated, then
  selected with `DYNAMO_BASE_TABLE`; in-app export/restore is intentionally not
  implemented.

## Known limitations and next steps

These are deliberate for the first version and are the places to optimize next:

- **Unindexed listings are still O(N).** Without a usable indexed condition or
  indexed sort, the whole collection is read through `gsi1` and filtered/sorted
  in memory. Declare `indexed: true` on fields used in `filter`/`sort`.
- **One index per query.** Queries push down at most one indexed field; there
  are no composite indexes, so filtering on field A while sorting by field B
  reads the candidates of whichever single index the planner chooses.
- **Write amplification.** Each indexed field adds up to three index items per
  record (eq, ascending sort, descending sort); an update that changes all
  indexed fields writes/deletes up to 6 actions per field inside the same
  transaction. The 15-field cap keeps a record transaction under DynamoDB's
  100-action limit.
- **Synchronous schema rebuilds.** Changing indexed fields rescans the
  collection and rewrites its index entries in the request; for very large
  collections run schema changes during maintenance. A failed rebuild leaves
  the collection pending with queries scanning until retried.
- **String fields do not push down ranges/sorts.** Ranges on string fields and
  indexed sorts by string fields fall back to scanning; cursor pagination is
  therefore unavailable for those sorts.
- **GSI eventual consistency.** `QueryAll` listings read `gsi1` and may briefly
  miss a record after a write on real AWS (DynamoDB Local is synchronous).
  Index-partition queries (`eq`/`range`) read the base table with consistent
  reads.
- **Hot partition.** All records of one collection share the `records#<id>`
  GSI partition and each index partition shares one key, bounded by DynamoDB's
  per-partition throughput and the 10 GB item-collection limit. Sharding or
  table-per-large-collection partitioning is the scale-out path.
- **Index value limits.** Indexed string values are capped at 400 bytes; values
  exceeding that fail validation on write (and schema changes validate existing
  records first).
- **Item size.** A record (including JSON fields) must fit DynamoDB's 400 KB
  item limit, lower than PocketBase's default request limits.
- **Relation joins scale with candidates.** Join filters fetch related
  records for each candidate (batch reads cached per request), so filtering an
  unindexed collection by a relation adds DynamoDB read requests per batch of
  candidates. Index the relation id itself for direct equality pushdown.
- **Relation cascade scan fallback.** Cascade deletes query an indexed single
  relation when available; otherwise they scan referencing collections via
  `gsi1` (eventually consistent on real AWS), so a record written just before
  a cascade delete can briefly be missed. Back-relations and multi-hop join
  filters are not implemented (they return 400); nested expand (up to depth 6)
  is.
- **Realtime latency and replay.** SSE events arrive through Streams polling
  (default 500 ms) plus stream propagation, usually around 1 second. Delivery
  is at-least-once with in-process dedupe only; crashes can replay an event and
  disconnected clients do not receive missed history. Subscription query
  options are not applied. Each API instance consumes all shards; set a stable
  unique `DYNAMO_BASE_STREAM_INSTANCE_ID` per instance so checkpoints do not
  share.
- **File lifecycle is best-effort.** Multipart parts are buffered in memory,
  range/resume downloads and thumbnails are not implemented, and S3 object
  cleanup runs as best-effort after database writes; a crash between an S3
  upload and the DynamoDB write can leave unreferenced objects that need an
  external prefix sweep.
- **Account, OTP, MFA and TOTP tokens are single-item per record/flow.**
  Requesting a new token replaces the previous one; unconsumed expired items
  remain until overwritten or the record/collection is deleted. Rate limits and
  cooldowns are process-local (plus persisted `lastSentAt` cooldown on the
  token item), so multiple API instances do not share request counters. A TOTP
  enrollment replaces any previous pending enrollment. TOTP is an additional
  second factor; the collection MFA option still requires password + OTP as the
  two built-in methods.
- **Operational settings/logs/backups:** settings store only non-secret
  overrides (secrets stay in environment variables); settings changes are cached
  for up to 5 seconds per instance. Request logs use a bounded async queue
  (dropping on overflow) and are bounded by DynamoDB TTL (TTL deletion is
  asynchronous); log queries cap DynamoDB work per request and page via cursor.
  Backups expose metadata only; restore and export remain AWS-side operations.
- **Not implemented yet:** back-relations, multi-hop join filters,
  JS/Go hooks, cron, view collections, and a Lambda adapter. The embedded admin
  UI is a custom Vue app under `/_/`, not PocketBase's prebuilt admin bundle.
- **OAuth2 limitations:** `userInfoURL` is required (id_token-only OIDC/JWKS
  validation is not implemented), avatar URLs mapped to file fields are not
  downloaded, and provider client secrets must resolve from environment
  variables via `clientSecretEnv`; raw `clientSecret` values are rejected.

## Configuration

| Variable                                      | Default       | Purpose                                                                               |
|-----------------------------------------------|---------------|---------------------------------------------------------------------------------------|
| `DYNAMO_BASE_TABLE`                           | `dynamo_base` | DynamoDB table name (auto-created on demand)                                          |
| `AWS_REGION`                                  | `us-east-1`   | DynamoDB and S3 region                                                                |
| `DYNAMO_BASE_ENDPOINT`                        | -             | custom endpoint, e.g. DynamoDB Local                                                  |
| `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` | SDK chain     | credentials; with a custom endpoint and no env keys, local dummy credentials are used |
| `DYNAMO_BASE_STREAM_INSTANCE_ID`              | `default`     | checkpoint scope for the realtime stream consumer; unique and stable per API instance |
| `DYNAMO_BASE_WAIT_TIMEOUT_SECONDS`            | `300`         | table creation and stream transition wait timeout                                     |
| `DYNAMO_BASE_METRICS_NAMESPACE`               | empty         | CloudWatch EMF namespace for realtime metrics; empty disables metrics                  |
| `DYNAMO_BASE_STREAM_RESUME_SKEW_SECONDS`      | `120`         | clock-skew tolerance when filtering resumed unseen-shard stream records               |
| `DYNAMO_BASE_CORS_ORIGINS`                    | empty         | comma-separated allowed browser origins; same-origin is always allowed; `*` only without credentials |
| `DYNAMO_BASE_CORS_ALLOW_CREDENTIALS`          | `false`       | send `Access-Control-Allow-Credentials`; cannot be combined with `*`                                   |
| `DYNAMO_BASE_TRUSTED_PROXIES`                 | empty         | comma-separated proxy IPs/CIDRs allowed to supply `X-Forwarded-For`/`X-Real-IP` for client IP limits   |
| `DYNAMO_BASE_MAX_BODY_BYTES`                  | `4194304`     | maximum JSON request body size in bytes; larger requests get `413`                                      |
| `DYNAMO_BASE_MAX_UPLOAD_BYTES`                | `67108864`    | maximum multipart record upload body size in bytes; larger requests get `413`                           |
| `DYNAMO_BASE_LOGS_ENABLED`                    | `true`        | enable DynamoDB persistence of structured request logs                                                     |
| `DYNAMO_BASE_LOG_RETENTION_DAYS`              | `30`          | log TTL retention in days (1-365)                                                                           |
| `DYNAMO_BASE_FILES_BUCKET`                    | empty         | private S3 bucket for record files; empty disables uploads with `503`                                   |
| `DYNAMO_BASE_FILES_ENDPOINT`                  | -             | custom S3 endpoint for MinIO/LocalStack; uses path-style addressing                                     |
| `DYNAMO_BASE_MAILER`                          | `disabled`    | account mail driver: `disabled`, `smtp` or `ses`                                                        |
| `DYNAMO_BASE_SMTP_HOST`                       | -             | SMTP server host (required for `smtp`)                                                                  |
| `DYNAMO_BASE_SMTP_PORT`                       | `587`         | SMTP port                                                                                                |
| `DYNAMO_BASE_SMTP_USERNAME`                   | empty         | SMTP username (optional)                                                                                |
| `DYNAMO_BASE_SMTP_PASSWORD`                   | empty         | SMTP password (optional, never logged)                                                                  |
| `DYNAMO_BASE_SMTP_FROM`                       | -             | SMTP From address (required for `smtp`)                                                                 |
| `DYNAMO_BASE_SMTP_TLS`                        | `true`        | use STARTTLS, or implicit TLS on port 465                                                               |
| `DYNAMO_BASE_SMTP_TIMEOUT_SECONDS`            | `15`          | SMTP dial and I/O timeout                                                                               |
| `DYNAMO_BASE_SES_FROM`                        | -             | verified SES sender address (required for `ses`)                                                        |
| `DYNAMO_BASE_SES_ENDPOINT`                    | -             | custom SES endpoint                                                                                     |
| `DYNAMO_BASE_APP_NAME`                        | `DynamoBase`  | app name in account email templates                                                                     |
| `DYNAMO_BASE_APP_URL`                         | `http://127.0.0.1:8090` | app base URL for account email links                                                           |
| `DYNAMO_BASE_MAIL_TEMPLATE_DIR`               | empty         | optional directory overriding embedded account email templates                                          |
| `DYNAMO_BASE_AUTH_TOKEN_TTL_SECONDS`          | `259200`      | account token lifetime in seconds (3 days)                                                              |
| `DYNAMO_BASE_AUTH_COOLDOWN_SECONDS`           | `60`          | resend cooldown per email/record and flow                                                               |
| `DYNAMO_BASE_AUTH_RATE_LIMIT_PER_MINUTE`      | `20`          | auth email request attempts per IP per minute                                                           |
| `DYNAMO_BASE_AUTH_MAX_CHALLENGE_ATTEMPTS`     | `5`           | maximum failures per OTP, MFA or TOTP challenge                                                          |
| `DYNAMO_BASE_AUTH_PEPPER`                     | empty         | base64 or hex 32-byte key HMAC-ing OTP codes at rest; empty disables OTP with `503`                      |
| `DYNAMO_BASE_TOTP_KEY`                        | empty         | base64 or hex 32-byte key encrypting TOTP secrets at rest; empty disables TOTP with `503`                |
| `DYNAMO_BASE_OAUTH2_REDIRECT_URLS`            | empty         | comma-separated exact OAuth2 redirect URL allowlist; empty allows request/AppURL origin + `/api/oauth2-redirect` |

The table is created automatically (on-demand billing, `gsi1`, DynamoDB
Streams with `NEW_AND_OLD_IMAGES`, TTL on `expiresAt` for operational logs) when
it does not exist, and an existing table without the stream gets it enabled on
startup. On real AWS the service also enables point-in-time recovery during
setup; DynamoDB Local does not implement backup APIs and reports that
capability as unsupported from `/api/backups`. An existing stream with another
view type is disabled and re-enabled with `NEW_AND_OLD_IMAGES`. Enabling it
needs `dynamodb:UpdateTable` once; the consumer needs
`dynamodb:DescribeStream`, `dynamodb:GetShardIterator` and
`dynamodb:GetRecords`. TTL/PITR setup needs the corresponding
`DescribeTimeToLive`, `UpdateTimeToLive`, `DescribeContinuousBackups`,
`UpdateContinuousBackups` and `ListBackups` permissions when the service owns
table initialization.

## Quick start (DynamoDB Local)

```bash
docker run -d --rm --name dynamodb-local -p 8001:8000 amazon/dynamodb-local:latest

export DYNAMO_BASE_ENDPOINT=http://localhost:8001
export AWS_REGION=us-east-1
export DYNAMO_BASE_TABLE=dynamo_base

go run . superuser upsert admin@example.com super-secret-1
go run . serve --http 127.0.0.1:8090
# admin UI: http://127.0.0.1:8090/_/
```

```bash
# login as superuser
curl -s -X POST http://127.0.0.1:8090/api/collections/_superusers/auth-with-password \
  -H 'Content-Type: application/json' \
  -d '{"identity":"admin@example.com","password":"super-secret-1"}'

# create a public base collection
curl -s -X POST http://127.0.0.1:8090/api/collections -H "Authorization: $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"posts","type":"base","fields":[{"name":"title","type":"text","required":true},{"name":"views","type":"number"}],"listRule":"","viewRule":"","createRule":"","updateRule":"","deleteRule":null}'

# create and filter records
curl -s -X POST http://127.0.0.1:8090/api/collections/posts/records \
  -H 'Content-Type: application/json' -d '{"title":"Hello","views":10}'
curl -s 'http://127.0.0.1:8090/api/collections/posts/records?filter=views%20%3E%205&sort=-views'
```

Pointing the same binary at real AWS uses the normal SDK credential chain; no
endpoint override is needed. The table is created on first start.

## Tests

```bash
# unit tests (filter engine) run anywhere
go test ./internal/filter

# admin UI handler tests
go test ./internal/adminui

# frontend unit/component tests and production build
cd frontend && bun install && bun run test && bun run build

# integration tests need DynamoDB Local
docker run -d --rm --name dynamodb-local -p 8001:8000 amazon/dynamodb-local:latest
DYNAMO_BASE_ENDPOINT=http://localhost:8001 go test ./... -count=1
```

The integration tests are skipped when `DYNAMO_BASE_ENDPOINT` is unset. Each
test run uses a unique table name.

AWS staging verification uses explicit staging mode with the SDK credential
chain and long table/stream timeouts:

```bash
AWS_REGION=us-east-1 DYNAMO_BASE_AWS_STAGING=1 \
  DYNAMO_BASE_TEST_TABLE_PREFIX=dbstg_localrun \
  DYNAMO_BASE_WAIT_TIMEOUT_SECONDS=300 \
  go test ./... -count=1 -timeout 30m
```

`scripts/aws-staging.sh` runs the full suite, a staging service workload with
latency and CloudWatch capacity measurements, alarms, and a backup/restore
drill; see [`docs/staging.md`](docs/staging.md) and the least-privilege
policies in [`docs/staging-iam-runtime-policy.json`](docs/staging-iam-runtime-policy.json)
and [`docs/staging-iam-policy.json`](docs/staging-iam-policy.json).

Realtime integration tests use DynamoDB Streams from DynamoDB Local and cover
SSE connect/subscribe, lifecycle events, rule filtering, validation and
checkpoint resume. `TestPocketBaseSDK` drives the API through the official
PocketBase JS SDK (`tests/sdk/run.mjs`): health, superuser auth, collections,
record CRUD, `pb.filter`, pagination, `fields` projection, API rules, auth
sign-up, login, refresh, `emailVisibility`, token-based owner access, declared
indexes, index reconciliation on updates/deletes, cursor pagination and
realtime subscriptions, relation validation, expand, join filters, set
modifiers and cascade deletes, plus multipart file uploads, `pb.files.getURL`,
protected file tokens, file replacement/append/subtract and deletion cleanup,
account email flows, OTP sign-in, MFA with OTP and TOTP enrollment/MFA,
`pb.createBatch()` commits and rollbacks, and the official SDK realtime OAuth2
redirect/code exchange flow.
Middleware tests cover CORS allowlist and preflight, security headers, body
limits, auth-header requests and SSE CORS.
`TestPocketBaseSDK` needs the SDK
installed and `bun` or `node` on PATH, and is skipped otherwise:

```bash
cd tests/sdk && bun install && cd ../..
DYNAMO_BASE_ENDPOINT=http://localhost:8001 go test ./internal/api -run TestPocketBaseSDK -count=1 -v
```
