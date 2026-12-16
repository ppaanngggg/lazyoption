package app

import (
	"sync"
	"time"
)

// Domain event topics published whenever application state mutates.
const (
	TopicStrategies        = "strategies"
	TopicAccountStrategies = "account_strategies"
	TopicSignals           = "signals"
	TopicOrders            = "orders"
	TopicTradeGroups       = "trade_groups"
	TopicReconciliation    = "reconciliation"
	TopicBrokerAccounts    = "broker_accounts"
	TopicExperiments       = "experiments"
	TopicPortfolios        = "portfolios"
	TopicMarketData        = "market_data"
	TopicSettings          = "settings"
)

// Event represents a state-change notification broadcast to live UI subscribers via SSE.
type Event struct {
	Topic      string `json:"topic"`
	Action     string `json:"action"`
	ResourceID int64  `json:"resource_id,omitempty"`
	Summary    string `json:"summary,omitempty"`
	Data       any    `json:"data,omitempty"`
	Timestamp  string `json:"timestamp"`
}

// EventBus is a lightweight thread-safe in-memory pub/sub fan-out for domain state changes.
type EventBus struct {
	mu     sync.RWMutex
	next   uint64
	closed bool
	subs   map[uint64]chan Event
}

// NewEventBus creates a new in-memory EventBus.
func NewEventBus() *EventBus {
	return &EventBus{subs: make(map[uint64]chan Event)}
}

// Subscribe registers a buffered subscriber channel and returns an unsubscribe function.
// If the EventBus is already closed, it returns an already-closed channel.
func (b *EventBus) Subscribe(bufSize int) (<-chan Event, func()) {
	if bufSize <= 0 {
		bufSize = 32
	}
	ch := make(chan Event, bufSize)
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	b.next++
	id := b.next
	b.subs[id] = ch
	b.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			b.mu.Lock()
			if _, ok := b.subs[id]; ok {
				delete(b.subs, id)
				close(ch)
			}
			b.mu.Unlock()
		})
	}
	return ch, unsub
}

// Close closes all active subscriber channels and prevents future subscriptions
// from blocking, allowing SSE handlers to exit cleanly on server shutdown.
func (b *EventBus) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for id, ch := range b.subs {
		delete(b.subs, id)
		close(ch)
	}
}

// Publish broadcasts an event to all active subscribers without blocking slow consumers.
func (b *EventBus) Publish(evt Event) {
	if b == nil {
		return
	}
	if evt.Timestamp == "" {
		evt.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return
	}
	for _, ch := range b.subs {
		select {
		case ch <- evt:
		default:
			// Drop if a slow consumer's buffer is full; never block mutations.
		}
	}
}
