// Package authtest holds an in-memory auth.Store for tests of auth and httpapi.
package authtest

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"time"

	"carbooking/internal/auth"
)

type session struct {
	userID  string
	expires time.Time
}

// MemStore implements auth.Store in memory. Sessions are keyed by hex of the
// id hash, exactly as the real store keys them by the bytea column.
type MemStore struct {
	mu       sync.Mutex
	accounts map[string]auth.Account // by id
	sessions map[string]session
	Calls    map[string]int // method name -> count, for tests
}

func NewMemStore() *MemStore {
	return &MemStore{accounts: map[string]auth.Account{}, sessions: map[string]session{}, Calls: map[string]int{}}
}

func key(h []byte) string { return string(h) }

func (m *MemStore) Add(a auth.Account) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.accounts[a.ID] = a
}

func (m *MemStore) Account(id string) auth.Account {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.accounts[id]
}

// SessionCount returns the number of stored sessions for userID ("" = all).
func (m *MemStore) SessionCount(userID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, s := range m.sessions {
		if userID == "" || s.userID == userID {
			n++
		}
	}
	return n
}

// HasSessionKey reports whether a stored session key equals the given bytes
// (used to prove the raw token is never what is stored).
func (m *MemStore) HasSessionKey(k []byte) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.sessions[key(k)]
	return ok
}

func (m *MemStore) AccountByEmployeeID(_ context.Context, emp string) (auth.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Calls["AccountByEmployeeID"]++
	for _, a := range m.accounts {
		if strings.EqualFold(a.EmployeeID, emp) {
			return a, nil
		}
	}
	return auth.Account{}, auth.ErrNotFound
}

func (m *MemStore) AccountByID(_ context.Context, id string) (auth.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Calls["AccountByID"]++
	a, ok := m.accounts[id]
	if !ok {
		return auth.Account{}, auth.ErrNotFound
	}
	return a, nil
}

func (m *MemStore) CreateSession(_ context.Context, s auth.NewSession) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[key(s.IDHash)] = session{userID: s.UserID, expires: s.ExpiresAt}
	return nil
}

func (m *MemStore) SessionAccount(_ context.Context, idHash []byte, now time.Time) (auth.Account, time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Calls["SessionAccount"]++
	s, ok := m.sessions[key(idHash)]
	if !ok || !s.expires.After(now) {
		return auth.Account{}, time.Time{}, auth.ErrNotFound
	}
	a := m.accounts[s.userID]
	if !a.IsActive {
		return auth.Account{}, time.Time{}, auth.ErrNotFound
	}
	a.PasswordHash = ""
	return a, s.expires, nil
}

func (m *MemStore) DeleteSession(_ context.Context, idHash []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, key(idHash))
	return nil
}

func (m *MemStore) SetPassword(_ context.Context, u auth.PasswordUpdate) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.accounts[u.UserID]
	if !ok {
		return auth.ErrNotFound
	}
	a.PasswordHash, a.MustChangePassword = u.Hash, u.MustChange
	m.accounts[u.UserID] = a
	if u.RevokeSessions {
		for k, s := range m.sessions {
			if s.userID == u.UserID && !bytes.Equal([]byte(k), u.KeepSession) {
				delete(m.sessions, k)
			}
		}
	}
	return nil
}

func (m *MemStore) DeleteExpiredSessions(_ context.Context, now time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for k, s := range m.sessions {
		if !s.expires.After(now) {
			delete(m.sessions, k)
			n++
		}
	}
	return n, nil
}
