package main

import "sync"

// store.go keeps one actor per session_id. Nights are fully isolated: a session
// owns every piece of state of its night (Rule Language §1.6 / Problem
// Statement §6), and the store only protects the session map itself.
type Store struct {
	mu sync.Mutex
	m  map[string]*Session
}

func NewStore() *Store { return &Store{m: map[string]*Session{}} }

// GetOrCreate returns the session for id, creating it on the first
// SESSION_START. The boolean reports whether it was created now.
func (st *Store) GetOrCreate(id string, cfg Config, accounts map[string]*Account) (*Session, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if s, ok := st.m[id]; ok {
		return s, false
	}
	s := newSession(id, cfg, accounts)
	st.m[id] = s
	return s, true
}

// Get looks up an existing night; a session exists only after SESSION_START.
func (st *Store) Get(id string) (*Session, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.m[id]
	return s, ok
}
