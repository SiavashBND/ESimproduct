package auth

import (
	"context"

	"github.com/google/uuid"
)

// Principal types.
const (
	PrincipalUser      = "user"
	PrincipalAPIClient = "api_client"
)

// Principal is the authenticated caller of a request.
type Principal struct {
	Type      string
	UserID    uuid.UUID // set when Type == user
	SessionID uuid.UUID // set when Type == user
	ClientID  uuid.UUID // set when Type == api_client
	RateLimit int       // per-minute override (API clients); 0 = default
	perms     map[string]struct{}
}

// ID returns the user or client id.
func (p *Principal) ID() uuid.UUID {
	if p.Type == PrincipalAPIClient {
		return p.ClientID
	}
	return p.UserID
}

// Can reports whether the principal holds the permission.
func (p *Principal) Can(code string) bool {
	_, ok := p.perms[code]
	return ok
}

// Permissions returns the sorted-insensitive permission codes.
func (p *Principal) Permissions() []string {
	out := make([]string, 0, len(p.perms))
	for k := range p.perms {
		out = append(out, k)
	}
	return out
}

type principalKey struct{}

// WithPrincipal stores p in ctx.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the authenticated principal, if any.
func PrincipalFrom(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(*Principal)
	return p, ok
}
