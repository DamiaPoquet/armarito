package events

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"
)

// Event is pushed over Server-Sent Events (/api/v1/events) on domain mutations.
type Event struct {
	Version   int64           `json:"version"`
	Topic     string          `json:"topic"`
	Timestamp string          `json:"timestamp"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// Hub tracks a version counter that increments on every change and notifies connected browsers live.
type Hub struct {
	version atomic.Int64

	mu   sync.RWMutex
	subs map[chan Event]struct{}
}

// NewHub initializes a Hub starting at version 1.
func NewHub() *Hub {
	h := &Hub{
		subs: make(map[chan Event]struct{}),
	}
	h.version.Store(1)
	return h
}

// Version returns the current change version number.
func (h *Hub) Version() int64 {
	return h.version.Load()
}

// Publish increments the global version and broadcasts an event to all subscribers.
// Slow subscribers have events dropped cleanly rather than blocking writers.
func (h *Hub) Publish(topic string, payload any) int64 {
	v := h.version.Add(1)
	var raw json.RawMessage
	if payload != nil {
		if b, err := json.Marshal(payload); err == nil {
			raw = b
		}
	}
	ev := Event{
		Version:   v,
		Topic:     topic,
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Payload:   raw,
	}

	h.mu.RLock()
	for ch := range h.subs {
		select {
		case ch <- ev:
		default:
		}
	}
	h.mu.RUnlock()
	return v
}

// Subscribe registers a buffered event channel automatically removed when ctx cancels.
func (h *Hub) Subscribe(ctx context.Context) <-chan Event {
	ch := make(chan Event, 32)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()

	go func() {
		<-ctx.Done()
		h.mu.Lock()
		delete(h.subs, ch)
		close(ch)
		h.mu.Unlock()
	}()
	return ch
}
