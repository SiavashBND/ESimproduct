// Package email manages organisation mail accounts hosted at a directory provider
// (Google Workspace Admin SDK, Directory API).
//
// All communication with the provider goes through DirectoryProvider. The real Google
// adapter is deliberately NOT implemented yet: it needs the official API reference in
// docs/vendor/google/ and real credentials (see docs/google-setup.md).
package email

import (
	"context"
	"errors"
	"time"
)

// RemoteUser is a user as reported by the provider.
type RemoteUser struct {
	ID        string
	Email     string
	FirstName string
	LastName  string
	Suspended bool
	CreatedAt time.Time
}

// CreateUserRequest asks the provider to create a user. The provider must force a password
// change at first login.
type CreateUserRequest struct {
	Email     string
	FirstName string
	LastName  string
	Password  string
}

// Provider errors; adapters wrap their transport/API errors with these so the service can
// classify them. ErrRateLimited and ErrUnavailable are retried with exponential backoff.
var (
	ErrNotFound    = errors.New("user not found at provider")
	ErrExists      = errors.New("user already exists at provider")
	ErrRateLimited = errors.New("provider rate limit reached")
	ErrUnavailable = errors.New("provider unavailable")
	ErrAuth        = errors.New("provider rejected the credentials")
	ErrInvalid     = errors.New("provider rejected the request")
)

// DirectoryProvider is the port between the system and the mail provider's directory API.
// Implementations must honour ctx cancellation and be safe for concurrent use.
type DirectoryProvider interface {
	CreateUser(ctx context.Context, r CreateUserRequest) (RemoteUser, error)
	GetUser(ctx context.Context, id string) (RemoteUser, error)
	UpdateUser(ctx context.Context, id string, firstName, lastName string) (RemoteUser, error)
	SetSuspended(ctx context.Context, id string, suspended bool) (RemoteUser, error)
	// ListUsers returns every user of the domain.
	ListUsers(ctx context.Context) ([]RemoteUser, error)
}

// ProviderRegistry maps provider keys (stored in email_accounts.provider) to implementations.
type ProviderRegistry map[string]DirectoryProvider

// Keys returns the registered provider keys.
func (r ProviderRegistry) Keys() []string {
	out := make([]string, 0, len(r))
	for k := range r {
		out = append(out, k)
	}
	return out
}
