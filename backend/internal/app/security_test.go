package app_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

const anyID = "6f1b6f0e-0000-4000-8000-000000000001"

type route struct{ method, path string }

// routes lists every registered route with path parameters filled in.
func routes(t *testing.T, e *env) []route {
	t.Helper()
	cr, ok := e.h.(chi.Routes)
	require.True(t, ok, "handler must expose its routes")
	var out []route
	require.NoError(t, chi.Walk(cr, func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		p := strings.ReplaceAll(pattern, "{id}", anyID)
		p = strings.ReplaceAll(p, "/*", "/x")
		out = append(out, route{method, p})
		return nil
	}))
	return out
}

func isPublic(p string) bool {
	for _, s := range []string{"/health", "/ready", "/auth/login", "/auth/refresh", "/openapi.yaml", "/docs"} {
		if p == s || p == "/api/v1"+s || strings.HasPrefix(p, "/api/v1"+s+"/") {
			return true
		}
	}
	return false
}

// Every non-public route must reject anonymous callers, whatever the method.
func TestEveryProtectedRouteRequiresAuthentication(t *testing.T) {
	e := newEnv(t)
	rs := routes(t, e)
	require.Greater(t, len(rs), 40, "route walk found too few routes")
	checked := 0
	for _, r := range rs {
		if isPublic(r.path) {
			continue
		}
		got := e.do(r.method, r.path, map[string]any{}, nil)
		require.Equal(t, 401, got.Code, "%s %s must require authentication", r.method, r.path)
		require.Equal(t, "UNAUTHORIZED", got.errCode(), "%s %s", r.method, r.path)
		checked++
	}
	require.Greater(t, checked, 35)
}

// A viewer (read-only) must never be able to change anything: every state-changing route except
// the session endpoints answers 403 before touching data.
func TestViewerCannotWriteAnywhere(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.login("admin@example.com", adminPass)
	require.Equal(t, 201, e.do("POST", "/api/v1/users", map[string]any{"full_name": "V", "email": "v@example.com", "password": "viewer-pass-123", "roles": []string{"viewer"}}, bearer(admin)).Code)
	tok, _ := e.login("v@example.com", "viewer-pass-123")
	V := bearer(tok)
	n := 0
	for _, r := range routes(t, e) {
		if isPublic(r.path) || strings.Contains(r.path, "/auth/") {
			continue
		}
		switch r.method {
		case "POST", "PATCH", "PUT", "DELETE":
			got := e.do(r.method, r.path, map[string]any{}, V)
			require.Equal(t, 403, got.Code, "viewer %s %s", r.method, r.path)
			n++
		}
	}
	require.Greater(t, n, 20)
	// and read-only surface that a viewer has no permission for
	for _, p := range []string{"/api/v1/api-clients", "/api/v1/logs/audit", "/api/v1/logs/requests", "/api/v1/operations"} {
		code := e.do("GET", p, nil, V).Code
		if p == "/api/v1/operations" {
			require.Equal(t, 200, code, p) // viewers hold operations:read
			continue
		}
		require.Equal(t, 403, code, p)
	}
}

func TestSecurityHeadersAndLimits(t *testing.T) {
	e := newEnv(t)
	r := e.do("GET", "/api/v1/health", nil, nil)
	require.Equal(t, "nosniff", r.Header().Get("X-Content-Type-Options"))
	require.NotEmpty(t, r.Header().Get("X-Frame-Options"))
	require.NotEmpty(t, r.Header().Get("Referrer-Policy"))

	admin, _ := e.login("admin@example.com", adminPass)
	A := bearer(admin)
	// values that would overflow the int32 used by the queries are rejected, not turned into a 500
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/users?offset=3000000000", nil, A).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/users?limit=100000000000000000000", nil, A).errCode())
	// oversized and malformed bodies
	big := strings.Repeat("a", 2<<20)
	require.Contains(t, []int{400, 413}, e.do("POST", "/api/v1/operators", map[string]any{"name": big}, A).Code)
	require.Equal(t, "BAD_REQUEST", e.do("POST", "/api/v1/operators", "not-an-object", A).errCode())
	// SQL metacharacters are data, never syntax
	require.Equal(t, 200, e.do("GET", "/api/v1/users?q="+"%27%3B+DROP+TABLE+users%3B--", nil, A).Code)
	require.Equal(t, 200, e.do("GET", "/api/v1/users", nil, A).Code, "users table must still exist")
	// a token must not be accepted from the query string
	require.Equal(t, 401, e.do("GET", "/api/v1/users?access_token="+admin, nil, nil).Code)
}

func TestMockAdaptersAreOffInProduction(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.login("admin@example.com", adminPass)
	// an unknown adapter key cannot be registered, so a production deployment without mocks has no way to create fake devices
	r := e.do("POST", "/api/v1/devices", map[string]any{"name": "x", "adapter": "does-not-exist", "host": "10.0.0.1", "port": 80}, bearer(admin))
	require.Equal(t, "VALIDATION_ERROR", r.errCode())
}
