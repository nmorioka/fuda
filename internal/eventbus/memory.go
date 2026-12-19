package eventbus

import (
	"context"
	"sync"

	"fuda/internal/auth"
	"fuda/internal/domain"
)

// MemoryBus is a tenant-partitioned in-memory pub/sub hub for SSE broadcasting.
type MemoryBus struct {
	mu          sync.RWMutex
	nextID      uint64
	subscribers map[string]map[uint64]chan domain.Event
}

func NewMemoryBus() *MemoryBus {
	return &MemoryBus{
		subscribers: make(map[string]map[uint64]chan domain.Event),
	}
}

func (b *MemoryBus) Publish(ctx context.Context, event domain.Event) {
	tenantID := event.TenantID
	if tenantID == "" {
		tenantID = auth.TenantIDFromContext(ctx)
		event.TenantID = tenantID
	}

	b.mu.RLock()
	subs := b.subscribers[tenantID]
	targets := make([]chan domain.Event, 0, len(subs))
	for _, ch := range subs {
		targets = append(targets, ch)
	}
	b.mu.RUnlock()

	for _, ch := range targets {
		select {
		case ch <- event:
		default:
			// Slow consumer: drop event rather than blocking publishers.
		}
	}
}

func (b *MemoryBus) Subscribe(ctx context.Context) (<-chan domain.Event, func()) {
	tenantID := auth.TenantIDFromContext(ctx)
	ch := make(chan domain.Event, 64)

	b.mu.Lock()
	b.nextID++
	id := b.nextID
	if b.subscribers[tenantID] == nil {
		b.subscribers[tenantID] = make(map[uint64]chan domain.Event)
	}
	b.subscribers[tenantID][id] = ch
	b.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			if subs := b.subscribers[tenantID]; subs != nil {
				delete(subs, id)
				if len(subs) == 0 {
					delete(b.subscribers, tenantID)
				}
			}
			b.mu.Unlock()
			close(ch)
		})
	}
	return ch, cancel
}
