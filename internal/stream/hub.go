package stream

import (
	"sync"
	"sync/atomic"
	"time"
)

// Event represents a live order status update pushed to connected WebSocket clients.
type Event struct {
	OrderID   string    `json:"order_id"`
	Status    string    `json:"status"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Hub manages per-order live status subscribers inside a single process.
// Delivery is best effort: slow or disconnected clients never block writes.
type Hub struct {
	mu     sync.RWMutex
	subs   map[string]map[chan Event]struct{}
	closed bool
	open   atomic.Int64
}

// NewHub initializes an empty Hub.
func NewHub() *Hub {
	return &Hub{
		subs: make(map[string]map[chan Event]struct{}),
	}
}

// Subscribe registers a subscriber channel for orderID and returns a cancel func.
func (h *Hub) Subscribe(orderID string) (<-chan Event, func()) {
	ch := make(chan Event, 16)

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	if h.subs[orderID] == nil {
		h.subs[orderID] = make(map[chan Event]struct{})
	}
	h.subs[orderID][ch] = struct{}{}
	h.open.Add(1)
	h.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			if set, ok := h.subs[orderID]; ok {
				if _, present := set[ch]; present {
					delete(set, ch)
					close(ch)
					h.open.Add(-1)
				}
				if len(set) == 0 {
					delete(h.subs, orderID)
				}
			}
			h.mu.Unlock()
		})
	}
	return ch, cancel
}

// Publish broadcasts ev to all active subscribers for orderID without blocking.
func (h *Hub) Publish(orderID string, ev Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for ch := range h.subs[orderID] {
		select {
		case ch <- ev:
		default:
			// Best effort: drop if client buffer is full; client reconciles via GET.
		}
	}
}

// OpenConnections returns the current number of active stream subscribers.
func (h *Hub) OpenConnections() int64 {
	return h.open.Load()
}

// Close terminates all active subscriber channels during server shutdown.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return
	}
	h.closed = true
	for orderID, set := range h.subs {
		for ch := range set {
			close(ch)
			h.open.Add(-1)
		}
		delete(h.subs, orderID)
	}
}
