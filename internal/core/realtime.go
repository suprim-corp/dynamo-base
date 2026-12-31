package core

import (
	"errors"
	"strings"
	"sync"
)

const (
	realtimeChannelSize    = 64
	maxRealtimeSubs        = 1000
	maxRealtimeTopicLength = 2500
)

var (
	ErrRealtimeClient = errors.New("missing or invalid realtime client")
	ErrRealtimeIP     = errors.New("invalid realtime client")
	ErrRealtimeAuth   = errors.New("realtime authorization mismatch")
)

// RealtimeMessage is one SSE event destined for a subscribed client.
type RealtimeMessage struct {
	Name string
	Data []byte
}

// RealtimeClient represents one open SSE connection.
type RealtimeClient struct {
	id            string
	ip            string
	out           chan RealtimeMessage
	actor         *Actor
	subscriptions []string
}

// ID returns the client connection id used by POST /api/realtime.
func (c *RealtimeClient) ID() string { return c.id }

// Messages returns the stream of events for this client.
func (c *RealtimeClient) Messages() <-chan RealtimeMessage { return c.out }

// RealtimeBroker tracks open realtime clients and their subscriptions.
type RealtimeBroker struct {
	mu      sync.Mutex
	clients map[string]*RealtimeClient
}

func newRealtimeBroker() *RealtimeBroker {
	return &RealtimeBroker{clients: map[string]*RealtimeClient{}}
}

// Register creates a new realtime connection for the given client IP.
func (b *RealtimeBroker) Register(ip string) *RealtimeClient {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := genID()
	for {
		if _, exists := b.clients[id]; !exists {
			break
		}
		id = genID()
	}
	c := &RealtimeClient{
		id:  id,
		ip:  ip,
		out: make(chan RealtimeMessage, realtimeChannelSize),
	}
	b.clients[id] = c
	return c
}

// SendOAuth2 delivers an OAuth2 redirect payload to the realtime client that
// owns the state client id and has an @oauth2 subscription. It returns false
// when the client is missing, on another IP, unsubscribed or the queue is full.
func (b *RealtimeBroker) SendOAuth2(state, ip string, data []byte) bool {
	if state == "" || len(state) > 255 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	client, ok := b.clients[state]
	if !ok || !containsString(client.subscriptions, "@oauth2") {
		return false
	}
	if client.ip != "" && ip != "" && client.ip != ip {
		return false
	}
	select {
	case client.out <- RealtimeMessage{Name: "@oauth2", Data: data}:
	default:
		return false
	}
	next := make([]string, 0, len(client.subscriptions))
	for _, topic := range client.subscriptions {
		if topic != "@oauth2" {
			next = append(next, topic)
		}
	}
	client.subscriptions = next
	return true
}

// Unregister removes a client and closes its event channel.
func (b *RealtimeBroker) Unregister(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c, ok := b.clients[id]
	if !ok {
		return
	}
	delete(b.clients, id)
	close(c.out)
}

// Subscribe replaces the client's subscription list. A guest client may
// upgrade to an authenticated actor, but an authenticated client cannot
// switch to a different actor.
func (b *RealtimeBroker) Subscribe(clientID, ip string, actor *Actor, subscriptions []string) error {
	if clientID == "" || len(clientID) > 255 {
		return ErrRealtimeClient
	}
	if len(subscriptions) > maxRealtimeSubs {
		return &ValidationError{Fields: map[string]string{"subscriptions": "Too many subscriptions."}}
	}
	for _, sub := range subscriptions {
		if sub == "" || len(sub) > maxRealtimeTopicLength || strings.ContainsAny(sub, "\r\n\x00") {
			return &ValidationError{Fields: map[string]string{"subscriptions": "Invalid subscription topic."}}
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	c, ok := b.clients[clientID]
	if !ok {
		return ErrRealtimeClient
	}
	if c.ip != "" && ip != "" && c.ip != ip {
		return ErrRealtimeIP
	}
	if c.actor != nil && !sameRealtimeActor(c.actor, actor) {
		return ErrRealtimeAuth
	}
	c.actor = actor
	c.subscriptions = append([]string(nil), subscriptions...)
	return nil
}

func (b *RealtimeBroker) resetAuthForCollection(cid string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, client := range b.clients {
		if client.actor != nil && collectionID(client.actor.Collection) == cid {
			client.actor = nil
		}
	}
}

func (b *RealtimeBroker) syncAuthRecord(col map[string]any, action string, record map[string]any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.syncAuthClientLocked(col, action, record)
}

func (b *RealtimeBroker) syncAuthClientLocked(col map[string]any, action string, record map[string]any) {
	if !collectionIsAuth(col) {
		return
	}
	cid := collectionID(col)
	rid := strVal(record, "id")
	for _, client := range b.clients {
		if client.actor == nil || collectionID(client.actor.Collection) != cid ||
			strVal(client.actor.Record, "id") != rid {
			continue
		}
		if action == "delete" ||
			strVal(client.actor.Record, "tokenKey") != strVal(record, "tokenKey") {
			client.actor = nil
			continue
		}
		client.actor = &Actor{
			Record:      record,
			Collection:  col,
			IsSuperuser: collectionName(col) == SuperusersCollection,
		}
	}
}

func sameRealtimeActor(a, b *Actor) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return strVal(a.Record, "id") == strVal(b.Record, "id") &&
		collectionID(a.Collection) == collectionID(b.Collection)
}

type realtimeMatch struct {
	key string
}

func splitRealtimeTopic(key string) (collectionKey, topic string, ok bool) {
	base := key
	if q := strings.IndexByte(base, '?'); q >= 0 {
		base = base[:q]
	}
	if base == "" {
		return "", "", false
	}
	if i := strings.IndexByte(base, '/'); i >= 0 {
		collectionKey = base[:i]
		topic = base[i+1:]
	} else {
		collectionKey = base
		topic = "*"
	}
	if collectionKey == "" || topic == "" {
		return "", "", false
	}
	return collectionKey, topic, true
}
