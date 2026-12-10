package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"tasktracker/internal/store"
)

const (
	eventStreamMIMEType = "text/event-stream"

	eventTaskUpserted = "task.upserted"
	eventTaskDeleted  = "task.deleted"
	eventBoardReload  = "board.reload"

	keepAliveInterval = 20 * time.Second
	clientBuffer      = 64
)

// Hub fans index changes out to the connected event streams. Publish never
// blocks: a client that cannot keep up is disconnected and reconnects on its own.
type Hub struct {
	mu      sync.Mutex
	clients map[chan store.Change]struct{}
}

// NewHub returns an empty event hub.
func NewHub() *Hub {
	return &Hub{clients: make(map[chan store.Change]struct{})}
}

// Publish delivers changes to every subscriber.
func (h *Hub) Publish(changes []store.Change) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for client := range h.clients {
		if deliver(client, changes) {
			continue
		}
		delete(h.clients, client)
		close(client)
	}
}

// Subscribe registers a client. The returned function must be called exactly
// once to release it; it is safe after Publish has dropped the client.
func (h *Hub) Subscribe() (<-chan store.Change, func()) {
	client := make(chan store.Change, clientBuffer)

	h.mu.Lock()
	h.clients[client] = struct{}{}
	h.mu.Unlock()

	return client, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := h.clients[client]; !ok {
			return
		}
		delete(h.clients, client)
		close(client)
	}
}

// Close ends every stream so connection handlers return before the shutdown
// deadline. Safe to call more than once.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()

	for client := range h.clients {
		delete(h.clients, client)
		close(client)
	}
}

func deliver(client chan store.Change, changes []store.Change) bool {
	for _, change := range changes {
		select {
		case client <- change:
		default:
			return false
		}
	}
	return true
}

func (h *handler) events(w http.ResponseWriter, r *http.Request) {
	if h.hub == nil {
		writeError(w, http.StatusInternalServerError, "internal", "event hub is not configured")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal", "streaming is not supported")
		return
	}

	changes, unsubscribe := h.hub.Subscribe()
	defer unsubscribe()

	w.Header().Set("Content-Type", eventStreamMIMEType)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	keepAlive := time.NewTicker(keepAliveInterval)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepAlive.C:
			if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
				slog.Debug("event stream keepalive failed", "error", err)
				return
			}
			flusher.Flush()
		case change, open := <-changes:
			if !open {
				return
			}
			if err := writeEvent(w, change); err != nil {
				slog.Debug("event stream write failed", "error", err)
				return
			}
			flusher.Flush()
		}
	}
}

func writeEvent(w io.Writer, change store.Change) error {
	name, data, err := encodeEvent(change)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data); err != nil {
		return fmt.Errorf("write event %q: %w", name, err)
	}
	return nil
}

func encodeEvent(change store.Change) (string, []byte, error) {
	switch change.Kind {
	case store.ChangeUpsert:
		data, err := json.Marshal(change.Task)
		if err != nil {
			return "", nil, fmt.Errorf("encode task %s: %w", change.ID, err)
		}
		return eventTaskUpserted, data, nil
	case store.ChangeDelete:
		data, err := json.Marshal(struct {
			ID string `json:"id"`
		}{ID: change.ID})
		if err != nil {
			return "", nil, fmt.Errorf("encode deleted id %s: %w", change.ID, err)
		}
		return eventTaskDeleted, data, nil
	case store.ChangeBoard:
		return eventBoardReload, []byte("{}"), nil
	default:
		return "", nil, fmt.Errorf("unknown change kind %d", change.Kind)
	}
}
