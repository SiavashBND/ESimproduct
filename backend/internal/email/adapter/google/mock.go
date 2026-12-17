// Package google will hold the Google Workspace Directory adapter. Until the official API
// reference and credentials are supplied it contains only Mock, an in-memory fake.
package google

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/siavashbnd/esimproduct/backend/internal/email"
)

// Mock simulates a Workspace domain.
type Mock struct {
	mu     sync.Mutex
	users  map[string]email.RemoteUser // id -> user
	next   int
	calls  map[string]int
	failN  map[string]int
	failEr map[string]error
	now    func() time.Time
}

// NewMock creates an empty Mock.
func NewMock() *Mock {
	return &Mock{users: map[string]email.RemoteUser{}, calls: map[string]int{}, failN: map[string]int{}, failEr: map[string]error{}, now: time.Now}
}

var _ email.DirectoryProvider = (*Mock)(nil)

// Seed adds a user that exists "at the provider" already and returns its id.
func (m *Mock) Seed(addr, first, last string, suspended bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.add(addr, first, last, suspended).ID
}

func (m *Mock) add(addr, first, last string, suspended bool) email.RemoteUser {
	m.next++
	u := email.RemoteUser{ID: fmt.Sprintf("mock-%d", m.next), Email: strings.ToLower(addr), FirstName: first, LastName: last, Suspended: suspended, CreatedAt: m.now()}
	m.users[u.ID] = u
	return u
}

// Remove deletes a user at the provider (simulates deletion in the Google console).
func (m *Mock) Remove(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.users, id)
}

// FailNext makes the next n calls of method (CreateUser, GetUser, UpdateUser, SetSuspended,
// ListUsers) fail with err.
func (m *Mock) FailNext(method string, n int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failN[method], m.failEr[method] = n, err
}

// FailAlways makes every call of method fail with err (nil clears it).
func (m *Mock) FailAlways(method string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err == nil {
		delete(m.failN, method)
		delete(m.failEr, method)
		return
	}
	m.failN[method], m.failEr[method] = 1<<30, err
}

// Calls returns how many times method was called.
func (m *Mock) Calls(method string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls[method]
}

// User returns the stored user by id.
func (m *Mock) User(id string) (email.RemoteUser, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	return u, ok
}

// enter records a call and applies scripted failures; the caller must hold no lock.
func (m *Mock) enter(ctx context.Context, method string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.calls[method]++
	if m.failN[method] > 0 {
		m.failN[method]--
		return fmt.Errorf("mock %s: %w", method, m.failEr[method])
	}
	return nil
}

// CreateUser implements email.DirectoryProvider.
func (m *Mock) CreateUser(ctx context.Context, r email.CreateUserRequest) (email.RemoteUser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter(ctx, "CreateUser"); err != nil {
		return email.RemoteUser{}, err
	}
	if len(r.Password) < 8 {
		return email.RemoteUser{}, fmt.Errorf("mock: password too short: %w", email.ErrInvalid)
	}
	for _, u := range m.users {
		if u.Email == strings.ToLower(r.Email) {
			return email.RemoteUser{}, fmt.Errorf("mock %q: %w", r.Email, email.ErrExists)
		}
	}
	return m.add(r.Email, r.FirstName, r.LastName, false), nil
}

// GetUser implements email.DirectoryProvider.
func (m *Mock) GetUser(ctx context.Context, id string) (email.RemoteUser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter(ctx, "GetUser"); err != nil {
		return email.RemoteUser{}, err
	}
	u, ok := m.users[id]
	if !ok {
		return email.RemoteUser{}, fmt.Errorf("mock %q: %w", id, email.ErrNotFound)
	}
	return u, nil
}

// UpdateUser implements email.DirectoryProvider.
func (m *Mock) UpdateUser(ctx context.Context, id, first, last string) (email.RemoteUser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter(ctx, "UpdateUser"); err != nil {
		return email.RemoteUser{}, err
	}
	u, ok := m.users[id]
	if !ok {
		return email.RemoteUser{}, fmt.Errorf("mock %q: %w", id, email.ErrNotFound)
	}
	u.FirstName, u.LastName = first, last
	m.users[id] = u
	return u, nil
}

// SetSuspended implements email.DirectoryProvider.
func (m *Mock) SetSuspended(ctx context.Context, id string, s bool) (email.RemoteUser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter(ctx, "SetSuspended"); err != nil {
		return email.RemoteUser{}, err
	}
	u, ok := m.users[id]
	if !ok {
		return email.RemoteUser{}, fmt.Errorf("mock %q: %w", id, email.ErrNotFound)
	}
	u.Suspended = s
	m.users[id] = u
	return u, nil
}

// ListUsers implements email.DirectoryProvider.
func (m *Mock) ListUsers(ctx context.Context) ([]email.RemoteUser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter(ctx, "ListUsers"); err != nil {
		return nil, err
	}
	out := make([]email.RemoteUser, 0, len(m.users))
	for _, u := range m.users {
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
