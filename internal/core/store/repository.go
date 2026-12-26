package store

import "sync"

// Repository provides a concurrency-safe generic container for immutable snapshots
// and atomic mutations, eliminating ad-hoc global mutex + struct access.
type Repository[T any] struct {
	mu    sync.RWMutex
	val   T
	clone func(T) T
}

// NewRepository creates a Repository with an optional deep-clone function.
func NewRepository[T any](initial T, cloneFn func(T) T) *Repository[T] {
	return &Repository[T]{val: initial, clone: cloneFn}
}

// Snapshot returns a safe copy of the current state.
func (r *Repository[T]) Snapshot() T {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.clone != nil {
		return r.clone(r.val)
	}
	return r.val
}

// Update executes fn under an exclusive write lock and returns the resulting snapshot.
func (r *Repository[T]) Update(fn func(*T)) T {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(&r.val)
	if r.clone != nil {
		return r.clone(r.val)
	}
	return r.val
}

// Replace overwrites the stored value under lock.
func (r *Repository[T]) Replace(next T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.val = next
}
