# dynamo-base

A PocketBase-compatible backend API that stores its data in Amazon DynamoDB.

It is a single Go binary exposing the PocketBase REST contract subset for
collections, records, API rules, password auth and superusers. It uses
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

| Item                  | pk                                 | sk     | Attributes                                                                           |
|-----------------------|------------------------------------|--------|--------------------------------------------------------------------------------------|
| Collection            | `collection#<id>`                  | `meta` | `data` (collection JSON)                                                             |
| Collection name alias | `collection_name#<name>`           | `meta` | `id`                                                                                 |
| Record                | `record#<collectionId>#<recordId>` | `data` | `data` (record JSON), `gsi1pk=records#<collectionId>`, `gsi1sk=<created>#<recordId>` |

- Collection creation, rename and deletion update metadata and the name alias in
  a single `TransactWriteItems` call with condition expressions for uniqueness.
- Record JSON is stored as a DynamoDB Map, preserving JSON types (numbers as
  `N`, arrays as `L`, objects as `M`, strings as `S`, null as `NULL`).
- Listing a collection queries `gsi1` ordered by `created` + id.
- `totalItems` comes from the fetched set, matching PocketBase's pagination
  envelope (`page`, `perPage`, `totalItems`, `totalPages`); `skipTotal=1`
  returns `-1` totals like PocketBase.

## Request flow

1. `Authorization` token is verified with HS256. The signing key is
   `record.tokenKey + collection.authToken.secret`, the same construction as
   PocketBase; changing a password rotates `tokenKey` and revokes old tokens.
2. API rules (`listRule`/`viewRule`/`createRule`/`updateRule`/`deleteRule`) and
   client `filter`/`sort` are evaluated with the `fexpr` AST in memory, with
   `@request.auth.*`, `@request.body.*`, `@request.query.*` and `@now`-style
   macros resolved from the request context. `null` rule means superuser only;
   `""` means public.
3. Records are validated against the collection schema (unknown/required
   fields, types, email format, password min length, unique auth email), then
   written with `PutItem` (`attribute_not_exists(pk)` on create).
4. Responses contain schema fields only; `password`/`tokenKey` never leave the
   server, hidden fields require a superuser, and the auth `email` is gated by
   `emailVisibility` unless the caller owns the record.

## Implemented API

| Method           | Path                                               | Notes                                                         |
|------------------|----------------------------------------------------|---------------------------------------------------------------|
| GET              | `/api/health`                                      | health check                                                  |
| GET/POST         | `/api/collections`                                 | superuser only, supports `filter`/`sort`/`page`/`perPage`     |
| GET/PATCH/DELETE | `/api/collections/{idOrName}`                      | superuser only; rename updates alias                          |
| DELETE           | `/api/collections/{idOrName}/truncate`             | superuser only                                                |
| GET/POST         | `/api/collections/{collection}/records`            | rules + `filter`/`sort`/`page`/`perPage`/`skipTotal`/`fields` |
| GET/PATCH/DELETE | `/api/collections/{collection}/records/{id}`       | rules apply; supports `fields` on view/create/update          |
| POST             | `/api/collections/{collection}/auth-with-password` | returns `{token, record}`                                     |
| POST             | `/api/collections/{collection}/auth-refresh`       | refreshable tokens (including expired ones)                   |
| POST             | `/api/collections/_superusers/auth-with-password`  | superuser login                                               |

Supported field types in record validation: `text`, `email`, `url`, `editor`,
`number`, `bool`, `date`, `autodate`, `select`, `json`, `relation`, `file`
(values stored as string arrays; uploads are not implemented), `password`.
Base and auth collections are supported; view collections are rejected.

Unsupported `fexpr` features return a clear 400 error: functions such as
`geoDistance`/`strftime`, relation join paths (`rel.field`) and relation
existence validation.

## Known limitations and next steps

These are deliberate for the first version and are the places to optimize next:

- **Listing is O(N) per collection request.** Every record of the collection is
  read through `gsi1`, then rules/filters/sorts are applied in memory. Small and
  medium collections work; large collections need filter pushdown (declared
  indexes in an index table or per-collection GSIs) and cursor pagination.
- **GSI eventual consistency.** A read immediately after a write may briefly
  miss the record on real AWS (DynamoDB Local is synchronous).
- **Hot partition.** All records of one collection share the `records#<id>`
  GSI partition, bounded by DynamoDB's per-partition throughput and the 10 GB
  item-collection limit. Sharding the listing index or using a table per large
  collection is the scale-out path.
- **Item size.** A record (including JSON fields) must fit DynamoDB's 400 KB
  item limit, lower than PocketBase's default request limits.
- **Not implemented yet:** realtime SSE (needs DynamoDB Streams + WebSocket or
  a long-running Streams consumer), relation `expand` and join filters, file
  uploads to S3, batch transactions (DynamoDB limits them to 100 items),
  OAuth2/OTP/MFA/email verification flows, JS/Go hooks, settings, logs, backups,
  cron, view collections, serving the PocketBase admin UI, and a Lambda adapter.

## Configuration

| Variable                                      | Default       | Purpose                                                                               |
|-----------------------------------------------|---------------|---------------------------------------------------------------------------------------|
| `DYNAMO_BASE_TABLE`                           | `dynamo_base` | DynamoDB table name (auto-created on demand)                                          |
| `AWS_REGION`                                  | `us-east-1`   | DynamoDB region                                                                       |
| `DYNAMO_BASE_ENDPOINT`                        | -             | custom endpoint, e.g. DynamoDB Local                                                  |
| `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` | SDK chain     | credentials; with a custom endpoint and no env keys, local dummy credentials are used |

The table is created automatically (on-demand billing, `gsi1`) when it does not
exist.

## Quick start (DynamoDB Local)

```bash
docker run -d --rm --name dynamodb-local -p 8001:8000 amazon/dynamodb-local:latest

export DYNAMO_BASE_ENDPOINT=http://localhost:8001
export AWS_REGION=us-east-1
export DYNAMO_BASE_TABLE=dynamo_base

go run . superuser upsert admin@example.com super-secret-1
go run . serve --http 127.0.0.1:8090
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

# integration tests need DynamoDB Local
docker run -d --rm --name dynamodb-local -p 8001:8000 amazon/dynamodb-local:latest
DYNAMO_BASE_ENDPOINT=http://localhost:8001 go test ./... -count=1
```

The integration tests are skipped when `DYNAMO_BASE_ENDPOINT` is unset. Each
test run uses a unique table name.

`TestPocketBaseSDK` drives the API through the official PocketBase JS SDK
(`tests/sdk/run.mjs`): health, superuser auth, collections, record CRUD,
`pb.filter`, pagination, `fields` projection, API rules, auth sign-up, login,
refresh, `emailVisibility` and token-based owner access. It needs the SDK
installed and `bun` or `node` on PATH, and is skipped otherwise:

```bash
cd tests/sdk && bun install && cd ../..
DYNAMO_BASE_ENDPOINT=http://localhost:8001 go test ./internal/api -run TestPocketBaseSDK -count=1 -v
```
