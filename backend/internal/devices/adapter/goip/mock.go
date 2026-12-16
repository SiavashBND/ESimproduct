// Package goip will hold the GoIP adapter. Until the vendor documentation is supplied it
// contains only Mock, a scriptable in-memory fake used by tests and development.
package goip

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/siavashbnd/esimproduct/backend/internal/devices"
)

// MockPassword is the only password the mock accepts for any device.
const MockPassword = "mock-pass"

// Mock simulates devices keyed by host. Unknown hosts get a healthy 4-port device,
// so `adapter: mock` works out of the box in development.
// Special hosts: names containing "down" are unreachable.
type Mock struct {
	mu    sync.Mutex
	ports map[string][]devices.PortStatus
	fail  map[string]error
	calls map[string]int
}

// NewMock creates a Mock.
func NewMock() *Mock {
	return &Mock{ports: map[string][]devices.PortStatus{}, fail: map[string]error{}, calls: map[string]int{}}
}

var _ devices.DeviceAdapter = (*Mock)(nil)

// SetPorts scripts the ports returned for host.
func (m *Mock) SetPorts(host string, ports []devices.PortStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ports[strings.ToLower(host)] = ports
}

// SetError makes every call for host fail with err (nil clears it).
func (m *Mock) SetError(host string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err == nil {
		delete(m.fail, strings.ToLower(host))
		return
	}
	m.fail[strings.ToLower(host)] = err
}

// Calls returns how many adapter calls were made for host.
func (m *Mock) Calls(host string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls[strings.ToLower(host)]
}

func (m *Mock) check(ctx context.Context, c devices.Connection) ([]devices.PortStatus, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	h := strings.ToLower(c.Host)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls[h]++
	if err := m.fail[h]; err != nil {
		return nil, err
	}
	if strings.Contains(h, "down") {
		return nil, fmt.Errorf("mock %s: %w", h, devices.ErrUnreachable)
	}
	if c.Password != MockPassword {
		return nil, fmt.Errorf("mock %s: %w", h, devices.ErrAuth)
	}
	if p, ok := m.ports[h]; ok {
		return append([]devices.PortStatus(nil), p...), nil
	}
	sig := 80
	return []devices.PortStatus{{No: 1, State: devices.PortUp, Signal: &sig}, {No: 2, State: devices.PortUp, Signal: &sig},
		{No: 3, State: devices.PortNoSIM}, {No: 4, State: devices.PortDown}}, nil
}

// GetStatus implements devices.DeviceAdapter.
func (m *Mock) GetStatus(ctx context.Context, c devices.Connection) (devices.DeviceStatus, error) {
	if _, err := m.check(ctx, c); err != nil {
		return devices.DeviceStatus{}, err
	}
	return devices.DeviceStatus{Firmware: "mock-1.0", Model: "MockGoIP-4", Serial: "MOCK-" + strings.ToUpper(c.Host)}, nil
}

// GetPorts implements devices.DeviceAdapter.
func (m *Mock) GetPorts(ctx context.Context, c devices.Connection) ([]devices.PortStatus, error) {
	return m.check(ctx, c)
}
