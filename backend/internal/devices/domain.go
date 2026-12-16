// Package devices manages GoIP gateways: registration, credential storage, status/port
// polling, events and connectivity tracking.
//
// All communication with hardware goes through DeviceAdapter. The real GoIP adapter is
// deliberately NOT implemented yet: it needs the vendor documentation (docs/vendor/goip/).
package devices

import (
	"context"
	"errors"
)

// Connection is everything an adapter needs to reach one device. Credentials are decrypted
// only for the duration of a call and never logged.
type Connection struct {
	Host     string
	Port     int
	Username string
	Password string
}

// DeviceStatus is the device-level state reported by an adapter.
type DeviceStatus struct {
	Firmware string
	Model    string
	Serial   string
}

// Port states understood by the system. Adapters map vendor states onto these.
const (
	PortUp      = "up"     // SIM registered / ready
	PortDown    = "down"   // port present but not registered
	PortNoSIM   = "no_sim" // no SIM inserted
	PortError   = "error"  // hardware / module error
	PortUnknown = "unknown"
	PortOffline = "offline" // device unreachable (set by the system, never by an adapter)
)

// PortStatus is the state of one GSM port.
type PortStatus struct {
	No     int
	State  string
	Signal *int // normalized 0..100; nil when unknown
}

// Adapter errors; adapters wrap their transport errors with these so the service can classify them.
var (
	ErrUnreachable = errors.New("device unreachable")
	ErrAuth        = errors.New("device rejected the credentials")
)

// DeviceAdapter is the port (hexagonal architecture) between the system and a GoIP model.
// Implementations must honour ctx cancellation and be safe for concurrent use.
type DeviceAdapter interface {
	// GetStatus verifies connectivity/credentials and returns device information.
	GetStatus(ctx context.Context, c Connection) (DeviceStatus, error)
	// GetPorts returns the current state of every port.
	GetPorts(ctx context.Context, c Connection) ([]PortStatus, error)
}

// Registry maps adapter keys (stored in devices.adapter) to implementations.
type Registry map[string]DeviceAdapter

// Keys returns the registered adapter keys.
func (r Registry) Keys() []string {
	out := make([]string, 0, len(r))
	for k := range r {
		out = append(out, k)
	}
	return out
}
