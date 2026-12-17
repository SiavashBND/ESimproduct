// Package lines manages SIM/eSIM lines, their assignment to users and device ports,
// eSIM profile synchronisation and expiry warnings.
//
// All communication with an eSIM provider goes through ESimProvider. The real provider
// adapter is deliberately NOT implemented yet: it needs the provider's official API
// documentation (docs/vendor/esim/).
package lines

import (
	"context"
	"errors"
	"time"
)

// Profile states understood by the system. Providers map their own states onto these.
const (
	StateUnknown   = "unknown"
	StateAvailable = "available" // profile exists but is not enabled
	StateActive    = "active"
	StateSuspended = "suspended"
	StateExpired   = "expired"
)

// Usage is consumption data; only providers that expose it fill it in.
type Usage struct {
	UsedBytes  int64  `json:"used_bytes"`
	LimitBytes *int64 `json:"limit_bytes,omitempty"`
}

// ProfileInfo is what a provider reports for one profile.
type ProfileInfo struct {
	Ref       string
	ICCID     string // empty when the provider does not return it
	State     string
	Usage     *Usage
	ExpiresAt *time.Time
}

// Provider errors; adapters wrap their transport errors with these so the service can classify them.
var (
	ErrProfileNotFound     = errors.New("profile not found at provider")
	ErrProviderUnavailable = errors.New("provider unavailable")
	ErrProviderAuth        = errors.New("provider rejected the credentials")
)

// ESimProvider is the port between the system and an eSIM provider's official API.
// Implementations must honour ctx cancellation and be safe for concurrent use.
type ESimProvider interface {
	// GetProfile returns the current state of one profile.
	GetProfile(ctx context.Context, ref string) (ProfileInfo, error)
}

// ProviderRegistry maps provider keys (stored in esim_profiles.provider) to implementations.
type ProviderRegistry map[string]ESimProvider

// Keys returns the registered provider keys.
func (r ProviderRegistry) Keys() []string {
	out := make([]string, 0, len(r))
	for k := range r {
		out = append(out, k)
	}
	return out
}
