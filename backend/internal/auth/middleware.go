package auth

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/middleware"
)

// Authenticate requires a valid Bearer token or X-API-Key, stores the Principal in the
// request context and applies the per-principal rate limit.
func (s *Service) Authenticate(lim *middleware.Limiter, userPerMin int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var (
				p   *Principal
				err error
			)
			switch {
			case strings.HasPrefix(r.Header.Get("Authorization"), "Bearer "):
				p, err = s.AuthenticateToken(r.Context(), strings.TrimSpace(r.Header.Get("Authorization")[7:]))
			case r.Header.Get("X-API-Key") != "":
				p, err = s.AuthenticateAPIKey(r.Context(), r.Header.Get("X-API-Key"))
			default:
				err = httpx.ErrUnauthorized
			}
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			m := httpx.MetaFrom(r.Context())
			id := p.ID()
			m.ActorID, m.ActorType = &id, p.Type

			limit := userPerMin
			if p.RateLimit > 0 {
				limit = p.RateLimit
			}
			if ok, retry := lim.Allow("principal:"+id.String(), limit); !ok {
				w.Header().Set("Retry-After", itoa(retry))
				httpx.WriteError(w, r, httpx.ErrRateLimited)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}

// Require returns a middleware that demands every listed permission (must run after Authenticate).
func Require(perms ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := PrincipalFrom(r.Context())
			if !ok {
				httpx.WriteError(w, r, httpx.ErrUnauthorized)
				return
			}
			for _, c := range perms {
				if !p.Can(c) {
					httpx.WriteError(w, r, httpx.ErrForbidden)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireUser rejects API-key callers (e.g. for session endpoints).
func RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := PrincipalFrom(r.Context()); !ok || p.Type != PrincipalUser {
			httpx.WriteError(w, r, httpx.ErrForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func itoa(n int) string { return strconv.Itoa(n) }
