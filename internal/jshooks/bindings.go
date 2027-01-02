package jshooks

import (
	"context"
	"fmt"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

// Bind installs JavaScript callbacks into the existing typed record hook API.
// Each invocation receives a detached, redacted event. Pre hooks copy only the
// event.record object back into the Go hook event, preserving core validation
// and immutable/server-owned fields.
func Bind(app *core.App, engine *Engine) error {
	if app == nil {
		return fmt.Errorf("javascript hooks: nil app")
	}
	if engine == nil {
		return fmt.Errorf("javascript hooks: nil engine")
	}
	for _, op := range []core.RecordOperation{core.RecordCreate, core.RecordUpdate, core.RecordDelete} {
		operation := op
		app.RegisterHook(operation, core.HookPre, bindRecordHook(engine, operation, true))
		app.RegisterHook(operation, core.HookPost, bindRecordHook(engine, operation, false))
	}
	return nil
}

func bindRecordHook(engine *Engine, op core.RecordOperation, pre bool) core.RecordHook {
	return func(ctx context.Context, event *core.HookContext) error {
		payload := recordPayload(event)
		patched, err := engine.InvokeEvent(ctx, RecordKind(pre), payload)
		if err != nil {
			return err
		}
		if pre {
			if record, ok := patched["record"].(map[string]any); ok {
				event.Record = cloneMap(record)
			}
		}
		return nil
	}
}

func RecordKind(pre bool) HookKind {
	if pre {
		return RecordPre
	}
	return RecordPost
}

func recordPayload(event *core.HookContext) map[string]any {
	if event == nil {
		return nil
	}
	payload := map[string]any{
		"record":     cloneMap(event.Record),
		"previous":   cloneMap(event.Previous),
		"collection": cloneMap(event.Collection),
		"operation":  string(event.Operation),
	}
	if event.Actor != nil {
		actorRecord := cloneMap(event.Actor.Record)
		delete(actorRecord, "password")
		delete(actorRecord, "tokenKey")
		payload["actor"] = map[string]any{
			"record":      actorRecord,
			"collection":  cloneMap(event.Actor.Collection),
			"isSuperuser": event.Actor.IsSuperuser,
		}
	}
	return payload
}
