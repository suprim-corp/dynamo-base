# Lifecycle hooks

DynamoBase exposes typed Go hooks for record, authentication and startup events.
Hooks are process-local callbacks; the JavaScript loader is future work and is
not part of the current API.

## Record hooks

Register a callback with `RegisterHook(operation, phase, callback)` and remove it
with `UnregisterHook(id)`. Operations are `RecordCreate`, `RecordUpdate` and
`RecordDelete`; phases are `HookPre` and `HookPost`.

Callbacks run in registration order. Pre hooks can cancel a write or mutate user
fields, and DynamoBase validates the result before persistence. Post hooks run
only after a successful commit. Their errors are logged and do not change the
committed response. Batch post hooks also wait for the transaction to commit.
Delete hooks receive an immutable view of the stored record. Cascade, truncate
and collection-cleanup deletes emit post hooks too.

Each `HookContext` contains cloned `Record`, `Previous`, `Actor` and `Collection`
values. Passwords, token keys, auth secrets, OAuth client secrets and
server-owned metadata are redacted or protected. Callbacks do not receive the
raw `App` or store.

A panic is a pre-hook error or a logged post-hook error. Each callback gets a
five-second context deadline and a recursion guard. The deadline cannot stop
CPU-bound code, so callbacks should honor `context.Context`.

```go
app.RegisterHook(core.RecordCreate, core.HookPre, func(ctx context.Context, event *core.HookContext) error {
    event.Record["slug"] = slugify(event.Record["title"])
    return nil
})
```

## Authentication hooks

Register with `RegisterAuthHook(callback)` and remove with
`UnregisterAuthHook(id)`. Authentication hooks run after a token is issued, in
registration order, for `AuthPassword`, `AuthOTP`, `AuthTOTP`, `AuthOAuth2` and
`AuthRefresh` operations. They are notification hooks: returned errors are logged
and do not fail or roll back authentication.

`AuthHookContext` provides cloned, redacted `Record`, `Actor`, `Collection` and
`Operation` values. Passwords, token keys, auth secrets, OAuth client secrets
and other server-owned fields never reach the callback. Panics are recovered and
logged. Each callback receives a five-second context deadline and the recursion
guard; the deadline cannot forcibly stop CPU-bound work.

## Startup hooks

Set an optional configuration snapshot with `SetStartupConfig(config)` and
register callbacks with `RegisterStartupHook(callback)`. `App.Start(ctx)` runs
startup hooks once, in registration order. Repeated calls return the result of
that first run. `UnregisterStartupHook(id)` removes a callback before startup.

Each `StartupHookContext` contains a detached `Config` snapshot. Secret-looking
configuration keys are redacted before callbacks receive it. A callback error,
panic or context timeout aborts startup and is returned by `Start`; later hooks
do not run. Each callback has a five-second deadline. A timeout returns the
context error, but cannot forcibly stop CPU-bound code.

There is currently no JavaScript hook loader. Loading hooks from JavaScript
remains future work and should not be assumed by integrations.
