package core

import (
	"context"
	"fmt"
)

type hookGuardKey struct{}

func hookGuarded(ctx context.Context) bool {
	v, _ := ctx.Value(hookGuardKey{}).(bool)
	return v
}

func ctxWithHookGuard(ctx context.Context) context.Context {
	return context.WithValue(ctx, hookGuardKey{}, true)
}

func callHook(ctx context.Context, fn RecordHook, event *HookContext) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("record hook panic: %v", recovered)
		}
	}()
	return fn(ctx, event)
}

func cloneActor(actor *Actor, col map[string]any) *Actor {
	if actor == nil {
		return nil
	}
	authorityCol := actor.Collection
	if _, ok := authorityCol["fields"]; !ok {
		authorityCol = col
	}
	return &Actor{Record: redactRecord(authorityCol, actor.Record), Collection: redactCollection(actor.Collection), IsSuperuser: actor.IsSuperuser}
}

func redactCollection(col map[string]any) map[string]any {
	out := deepCloneMap(col)
	if authToken, ok := out["authToken"].(map[string]any); ok {
		delete(authToken, "secret")
	}
	if oauth2, ok := out["oauth2"].(map[string]any); ok {
		delete(oauth2, "clientSecret")
		if providers, ok := oauth2["providers"].([]any); ok {
			for _, provider := range providers {
				if p, ok := provider.(map[string]any); ok {
					delete(p, "clientSecret")
				}
			}
		}
	}
	return out
}

func mergeHookRecord(col map[string]any, original, hooked map[string]any) map[string]any {
	out := deepCloneMap(original)
	for k, v := range hooked {
		if k == "id" || k == "created" || k == "updated" || k == "collectionId" || k == "collectionName" {
			continue
		}
		if collectionIsAuth(col) && (k == "password" || k == "tokenKey" || k == "verified" || k == "emailVisibility") {
			continue
		}
		out[k] = deepCloneValue(v)
	}
	return out
}
