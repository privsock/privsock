package sqldb

import (
	"context"
	"sync"
	"time"

	"privsock/internal/i18n"
)

// MetaTimeout bounds the introspection, DDL and BuildSQL queries.
const MetaTimeout = 2 * time.Minute

// MetaCtx is the context of the introspection queries.
func MetaCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), MetaTimeout)
}

// ErrNotConnected is the error of a call on a tab (or a console) that is not
// connected, or no longer.
func ErrNotConnected() error { return i18n.Error("db.database_tab_not_connected") }

// Registry holds sessions by ID, safe for concurrent use: the tabs of an
// engine's Manager, the consoles of a tab. A session leaving the registry
// (replaced, removed, closed with it) is closed, never leaked. The zero value
// is ready to use.
type Registry[T interface {
	comparable
	Close()
}] struct {
	mu     sync.Mutex
	items  map[string]T
	closed bool // Close called: no new session
}

// Get returns the session id (ErrNotConnected when there is none).
func (r *Registry[T]) Get(id string) (T, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.items[id]
	if !ok {
		return v, ErrNotConnected()
	}
	return v, nil
}

// GetOrCreate returns the session id, created by create on first use
// (ErrNotConnected once the registry is closed).
func (r *Registry[T]) GetOrCreate(id string, create func() T) (T, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		var zero T
		return zero, ErrNotConnected()
	}
	v, ok := r.items[id]
	if !ok {
		v = create()
		r.put(id, v)
	}
	return v, nil
}

// Put records a session; the one it replaces (two concurrent Open of a tab)
// is closed. On a closed registry, v is closed at once.
func (r *Registry[T]) Put(id string, v T) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		v.Close()
		return
	}
	old, ok := r.items[id]
	r.put(id, v)
	r.mu.Unlock()
	if ok && old != v {
		old.Close()
	}
}

func (r *Registry[T]) put(id string, v T) {
	if r.items == nil {
		r.items = map[string]T{}
	}
	r.items[id] = v
}

// Remove closes and forgets the session id, if any.
func (r *Registry[T]) Remove(id string) {
	r.mu.Lock()
	v, ok := r.items[id]
	delete(r.items, id)
	r.mu.Unlock()
	if ok {
		v.Close()
	}
}

// All returns the sessions (in no particular order).
func (r *Registry[T]) All() []T {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]T, 0, len(r.items))
	for _, v := range r.items {
		out = append(out, v)
	}
	return out
}

// CloseAll closes every session, in parallel; the registry stays usable.
func (r *Registry[T]) CloseAll() { r.closeAll(false) }

// Close closes every session and refuses new ones (GetOrCreate): the
// registry of a tab being closed.
func (r *Registry[T]) Close() { r.closeAll(true) }

func (r *Registry[T]) closeAll(final bool) {
	r.mu.Lock()
	items := r.items
	r.items = nil
	if final {
		r.closed = true
	}
	r.mu.Unlock()
	var wg sync.WaitGroup
	for _, v := range items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v.Close()
		}()
	}
	wg.Wait()
}
