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

Auth-event hooks, startup hooks and the optional JavaScript loader remain tracked
separately under issue #12.
