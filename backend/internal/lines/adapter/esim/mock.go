// Package esim will hold the eSIM provider adapter. Until the provider's API documentation
// is supplied it contains only Mock, a scriptable in-memory fake for tests and development.
package esim

import (
	"context"
	"fmt"
	"sync"

	"github.com/siavashbnd/esimproduct/backend/internal/lines"
)

// Mock simulates a provider keyed by profile reference. Unknown refs are "not found".
type Mock struct {
	mu       sync.Mutex
	profiles map[string]lines.ProfileInfo
	fail     map[string]error
	calls    map[string]int
}

// NewMock creates a Mock.
func NewMock() *Mock {
	return &Mock{profiles: map[string]lines.ProfileInfo{}, fail: map[string]error{}, calls: map[string]int{}}
}

var _ lines.ESimProvider = (*Mock)(nil)

// Set scripts the profile returned for ref.
func (m *Mock) Set(ref string, p lines.ProfileInfo) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p.Ref = ref
	m.profiles[ref] = p
}

// SetError makes calls for ref fail with err (nil clears it).
func (m *Mock) SetError(ref string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err == nil {
		delete(m.fail, ref)
		return
	}
	m.fail[ref] = err
}

// Calls returns how many calls were made for ref.
func (m *Mock) Calls(ref string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls[ref]
}

// GetProfile implements lines.ESimProvider.
func (m *Mock) GetProfile(ctx context.Context, ref string) (lines.ProfileInfo, error) {
	if err := ctx.Err(); err != nil {
		return lines.ProfileInfo{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls[ref]++
	if err := m.fail[ref]; err != nil {
		return lines.ProfileInfo{}, err
	}
	p, ok := m.profiles[ref]
	if !ok {
		return lines.ProfileInfo{}, fmt.Errorf("mock %q: %w", ref, lines.ErrProfileNotFound)
	}
	return p, nil
}
