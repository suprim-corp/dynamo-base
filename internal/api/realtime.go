package api

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

const (
	realtimeIdleTimeout = 5 * time.Minute
	realtimeMaxTimeout  = 30 * time.Minute
)

func (s *Server) handleRealtimeConnect(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "Streaming is not supported.", nil)
		return
	}
	if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil &&
		!errors.Is(err, http.ErrNotSupported) {
		writeError(w, http.StatusInternalServerError, "Failed to initialize SSE connection.", nil)
		return
	}

	broker := s.app.Realtime()
	client := broker.Register(requestIP(r))
	defer broker.Unregister(client.ID())

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	connectData := []byte(`{"clientId":"` + client.ID() + `"}`)
	if err := writeSSE(w, client.ID(), "PB_CONNECT", connectData); err != nil {
		return
	}
	flusher.Flush()

	idleTimer := time.NewTimer(realtimeIdleTimeout)
	defer idleTimer.Stop()
	maxTimer := time.NewTimer(realtimeMaxTimeout)
	defer maxTimer.Stop()

	for {
		select {
		case msg, ok := <-client.Messages():
			if !ok {
				return
			}
			if err := writeSSE(w, client.ID(), msg.Name, msg.Data); err != nil {
				return
			}
			flusher.Flush()
			if !idleTimer.Stop() {
				select {
				case <-idleTimer.C:
				default:
				}
			}
			idleTimer.Reset(realtimeIdleTimeout)
		case <-idleTimer.C:
			return
		case <-maxTimer.C:
			return
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) handleRealtimeSubscribe(w http.ResponseWriter, r *http.Request) {
	body, err := decodeBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Failed to read the submitted data.", nil)
		return
	}
	clientID, _ := body["clientId"].(string)
	if clientID == "" || len(clientID) > 255 {
		writeError(w, http.StatusBadRequest, "Invalid realtime client id.", nil)
		return
	}
	subscriptions, ok := parseRealtimeSubscriptions(body["subscriptions"])
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid subscriptions.", nil)
		return
	}

	err = s.app.Realtime().Subscribe(clientID, requestIP(r), s.actor(r), subscriptions)
	if err != nil {
		switch {
		case errors.Is(err, core.ErrRealtimeClient):
			writeError(w, http.StatusNotFound, "Missing or invalid client id.", nil)
		case errors.Is(err, core.ErrRealtimeIP):
			writeError(w, http.StatusBadRequest, "Invalid realtime client.", nil)
		case errors.Is(err, core.ErrRealtimeAuth):
			writeError(w, http.StatusForbidden, "The current and previous request authorization don't match.", nil)
		default:
			s.handleError(w, r, err, "An error occurred while validating the submitted data.")
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseRealtimeSubscriptions(raw any) ([]string, bool) {
	if raw == nil {
		return []string{}, true
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func writeSSE(w io.Writer, id, event string, data []byte) error {
	_, err := fmt.Fprintf(w, "id:%s\nevent:%s\ndata:%s\n\n", id, event, data)
	return err
}

func requestIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
