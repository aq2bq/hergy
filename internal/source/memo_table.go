package source

import "sync"

// MemoTable serializes access to readings kept for a caller's lifetime.
type MemoTable[K comparable, V any] struct {
	mu      sync.Mutex
	entries map[K]V
}

// Lock returns the mutable entries and the function that releases them.
// Do not access the map after releasing it.
func (m *MemoTable[K, V]) Lock() (map[K]V, func()) {
	m.mu.Lock()
	if m.entries == nil {
		m.entries = make(map[K]V)
	}
	return m.entries, m.mu.Unlock
}
