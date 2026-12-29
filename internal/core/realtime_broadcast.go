package core

import (
	"context"
	"encoding/json"

	"github.com/suprim-corp/dynamo-base/internal/filter"
)

// PublishRecordChange broadcasts one stream-record change to matching
// realtime subscriptions after checking collection API rules and present
// field visibility for each client.
func (a *App) PublishRecordChange(ctx context.Context, action, collectionID string, record map[string]any) error {
	if record == nil {
		return nil
	}
	col, err := a.st.GetCollection(ctx, collectionID)
	if err != nil || col == nil {
		return err
	}
	a.realtime.broadcastRecord(col, action, record)
	return nil
}

func (b *RealtimeBroker) broadcastRecord(col map[string]any, action string, record map[string]any) {
	cid := collectionID(col)
	name := collectionName(col)
	rid := strVal(record, "id")
	listRule := collectionRule(col, "listRule")
	viewRule := collectionRule(col, "viewRule")

	b.mu.Lock()
	defer b.mu.Unlock()
	b.syncAuthClientLocked(col, action, record)
	for _, client := range b.clients {
		var matches []realtimeMatch
		for _, key := range client.subscriptions {
			colKey, topic, ok := splitRealtimeTopic(key)
			if !ok || (colKey != cid && colKey != name) {
				continue
			}
			if topic != "*" && topic != rid {
				continue
			}
			rule := listRule
			if topic != "*" {
				rule = viewRule
			}
			allowed, err := ruleAllows(rule, client.actor.IsSuper(), &filter.Context{
				Record: record,
				Auth:   client.actor.AuthMap(),
			})
			if err != nil || !allowed {
				continue
			}
			matches = append(matches, realtimeMatch{key: key})
		}
		if len(matches) == 0 {
			continue
		}
		presented := presentRecord(col, record, client.actor, false)
		payload, err := json.Marshal(map[string]any{
			"action": action,
			"record": presented,
		})
		if err != nil {
			continue
		}
		clientGone := false
		for _, match := range matches {
			select {
			case client.out <- RealtimeMessage{Name: match.key, Data: payload}:
			default:
				delete(b.clients, client.id)
				close(client.out)
				clientGone = true
			}
			if clientGone {
				break
			}
		}
	}
}
