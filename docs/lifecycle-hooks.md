# Lifecycle hooks

DynamoBase exposes typed Go hooks for record create, update and delete operations.

## Scope

Hooks run in deterministic registration order. Pre hooks can cancel a write or
mutate user fields; DynamoBase revalidates the result before persistence. Post
hooks run after a successful commit. Post-hook errors are logged and do not
change a committed response. Batch post hooks run only after the transaction
commits.

Delete hooks receive an immutable view of the stored record. Internal cascade,
truncate and collection cleanup paths also emit delete post hooks.

The hook context contains cloned record, previous record, actor and collection
maps. Passwords, token keys, auth secrets, OAuth client secrets and server-owned
metadata are redacted or protected. Hooks do not receive the raw `App` or store.

A hook panic becomes a pre-hook error or a logged post-hook error. Hook calls
carry a five-second context deadline and a recursion guard. Hooks should honor
`context.Context`; the deadline cannot forcibly stop CPU-bound code.

## Example

```go
app.RegisterHook(core.RecordCreate, core.HookPre, func(ctx context.Context, event *core.HookContext) error {
    event.Record["slug"] = slugify(event.Record["title"])
    return nil
})
```

## JavaScript hooks

Set `DYNAMO_BASE_JS_HOOKS_DIR` to a directory containing direct, regular `*.pb.js`
files. DynamoBase ignores nested files, symlinks and other extensions, then loads
files in lexical order. At most 100 scripts are loaded and each script is capped
at 1 MiB. Scripts compile in strict mode before the server starts; a compile or
load error prevents startup.

Set `DYNAMO_BASE_JS_HOOKS_TIMEOUT` to bound each JavaScript invocation. The value
is an integer in milliseconds from 1 to 30000, and the default is 1000
milliseconds. Set `DYNAMO_BASE_JS_HOOKS_MAX_STACK` to a positive integer to
limit the Goja call stack; the default is 1024. Invalid values fail startup.
Each invocation gets a new Goja runtime. Scripts receive only detached, redacted
payloads and cannot access the filesystem, network, store or `App`. A timeout or
context cancellation interrupts JavaScript bytecode. This is best effort:
Goja built-ins executing native Go code are not forcibly preempted, so hooks must
not rely on the timeout to stop a blocking native operation.

Scripts currently register record callbacks with `onRecordPre` and
`onRecordPost` (snake_case aliases are also accepted) for create, update and
delete records. Pre-hook failures abort the write. Post-hook failures are logged
after the operation. Hook payloads include detached `record`, `previous`,
`collection`, `operation` and (when present) `actor` values. Passwords,
token keys, auth secrets, OAuth client secrets and server-owned metadata are
redacted before payloads reach JavaScript. Auth-event and startup JavaScript
callbacks remain follow-up work; typed Go hooks cover those lifecycle points.
