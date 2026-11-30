package events

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Event represents any domain event within the application.
type Event interface {
	EventName() string
}

// Handler defines a callback for processing an event asynchronously or synchronously.
type Handler func(ctx context.Context, event Event) error

// Bus defines the event publisher and subscriber interface.
type Bus interface {
	Subscribe(eventName string, handler Handler)
	Publish(ctx context.Context, event Event)
}

type subscriber struct {
	id      uint64
	handler Handler
}

// MemoryBus is a thread-safe in-memory Event Bus.
type MemoryBus struct {
	mu       sync.RWMutex
	nextID   uint64
	handlers map[string][]subscriber
	wg       sync.WaitGroup
}

var (
	defaultBus *MemoryBus
	once       sync.Once
)

// Default returns the singleton in-memory event bus.
func Default() *MemoryBus {
	once.Do(func() {
		defaultBus = NewMemoryBus()
	})
	return defaultBus
}

// NewMemoryBus creates a new in-memory event bus.
func NewMemoryBus() *MemoryBus {
	return &MemoryBus{
		handlers: make(map[string][]subscriber),
	}
}

// Subscribe registers an event handler for a specific event name.
func (b *MemoryBus) Subscribe(eventName string, handler Handler) {
	_ = b.SubscribeCancelable(eventName, handler)
}

// SubscribeCancelable registers an event handler and returns a function that removes it cleanly.
func (b *MemoryBus) SubscribeCancelable(eventName string, handler Handler) func() {
	b.mu.Lock()
	b.nextID++
	subID := b.nextID
	b.handlers[eventName] = append(b.handlers[eventName], subscriber{
		id:      subID,
		handler: handler,
	})
	b.mu.Unlock()

	var unsubOnce sync.Once
	return func() {
		unsubOnce.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			subs := b.handlers[eventName]
			for i, s := range subs {
				if s.id == subID {
					b.handlers[eventName] = append(subs[:i], subs[i+1:]...)
					break
				}
			}
			if len(b.handlers[eventName]) == 0 {
				delete(b.handlers, eventName)
			}
		})
	}
}

// Publish distributes the event asynchronously to all subscribed handlers.
// The context is detached from request cancellation using context.WithoutCancel,
// given a 15-second execution budget, and tracked via WaitGroup for graceful shutdown.
func (b *MemoryBus) Publish(ctx context.Context, event Event) {
	b.mu.RLock()
	subs := append([]subscriber(nil), b.handlers[event.EventName()]...)
	b.mu.RUnlock()

	if len(subs) == 0 {
		return
	}

	asyncCtx := context.WithoutCancel(ctx)

	for _, s := range subs {
		handler := s.handler
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			defer func() {
				if r := recover(); r != nil {
					slog.Error("EventBus Panic", "event", event.EventName(), "panic", r)
				}
			}()

			timeoutCtx, cancel := context.WithTimeout(asyncCtx, 15*time.Second)
			defer cancel()

			if err := handler(timeoutCtx, event); err != nil {
				slog.Error("EventBus handler error", "event", event.EventName(), "error", err)
			}
		}()
	}
}

// Shutdown waits for active event handlers to complete or until the context expires.
func (b *MemoryBus) Shutdown(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		b.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
