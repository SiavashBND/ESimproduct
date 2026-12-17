package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/siavashbnd/esimproduct/backend/internal/app"
	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/auth"
	"github.com/siavashbnd/esimproduct/backend/internal/devices"
	"github.com/siavashbnd/esimproduct/backend/internal/devices/adapter/goip"
	"github.com/siavashbnd/esimproduct/backend/internal/email"
	"github.com/siavashbnd/esimproduct/backend/internal/email/adapter/google"
	"github.com/siavashbnd/esimproduct/backend/internal/lines"
	"github.com/siavashbnd/esimproduct/backend/internal/lines/adapter/esim"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/config"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/crypto"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/middleware"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/testutil"
)

const adminPass = "admin-pass-12345"

type env struct {
	mock    *goip.Mock
	esim    *esim.Mock
	mail    *google.Mock
	t       *testing.T
	h       http.Handler
	reqLogs *audit.RequestLogWriter
}

func newEnv(t *testing.T, mutate ...func(*config.Config)) *env {
	t.Helper()
	pool := testutil.NewDB(t)
	cfg := &config.Config{
		Env: "test", JWTSecret: []byte(strings.Repeat("j", 32)), AccessTTL: 15 * 60e9, RefreshTTL: 3600e9,
		RateLimitPerMin: 1000, LoginRateLimitPerMin: 5, CORSOrigins: []string{"http://panel.test"},
	}
	for _, m := range mutate {
		m(cfg)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rl := audit.NewRequestLogWriter(pool, log)
	cipher, err := crypto.New(make([]byte, 32))
	require.NoError(t, err)
	mock := goip.NewMock()
	esimMock := esim.NewMock()
	mailMock := google.NewMock()
	if cfg.EmailProvider == "" {
		cfg.EmailProvider = "mock"
	}
	h, svcs, err := app.New(app.Deps{Cipher: cipher, Adapters: devices.Registry{"mock": mock}, ESimProviders: lines.ProviderRegistry{"mock": esimMock}, MailProviders: email.ProviderRegistry{"mock": mailMock}, Cfg: cfg, Log: log, Pool: pool,
		Hasher: auth.NewHasher(auth.HashParams{MemoryKiB: 8, Time: 1, Threads: 1}), Limiter: middleware.NewLimiter(ctx), ReqLog: rl})
	require.NoError(t, err)
	created, err := svcs.Users.EnsureAdmin(ctx, "admin@example.com", adminPass, "Admin")
	require.NoError(t, err)
	require.True(t, created)
	return &env{mock: mock, esim: esimMock, mail: mailMock, t: t, h: h, reqLogs: rl}
}

type resp struct {
	*httptest.ResponseRecorder
	t *testing.T
}

func (r resp) json() map[string]any {
	var m map[string]any
	require.NoError(r.t, json.Unmarshal(r.Body.Bytes(), &m), r.Body.String())
	return m
}

func (r resp) errCode() string {
	e, ok := r.json()["error"].(map[string]any)
	require.True(r.t, ok, "no error body: %s", r.Body.String())
	c, _ := e["code"].(string)
	return c
}

func (e *env) do(method, path string, body any, hdr map[string]string) resp {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	req.RemoteAddr = "192.0.2.1:5555"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return resp{rec, e.t}
}

func bearer(tok string) map[string]string { return map[string]string{"Authorization": "Bearer " + tok} }

func (e *env) login(email, pass string) (token string, cookie *http.Cookie) {
	e.t.Helper()
	r := e.do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": pass}, nil)
	require.Equal(e.t, 200, r.Code, r.Body.String())
	for _, c := range r.Result().Cookies() {
		if c.Name == "refresh_token" {
			cookie = c
		}
	}
	return r.json()["access_token"].(string), cookie
}

func TestSystemEndpoints(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"/health", "/ready", "/api/v1/health", "/api/v1/ready"} {
		require.Equal(t, 200, e.do("GET", p, nil, nil).Code, p)
	}
	spec := e.do("GET", "/api/v1/openapi.yaml", nil, nil)
	require.Equal(t, 200, spec.Code)
	require.Contains(t, spec.Body.String(), "openapi: 3.1.0")
	docs := e.do("GET", "/api/v1/docs", nil, nil)
	require.Equal(t, 200, docs.Code)
	require.Contains(t, docs.Body.String(), "swagger-ui-bundle.js")
	for _, a := range []string{"swagger-ui.css", "swagger-ui-bundle.js", "init.js"} {
		require.Equal(t, 200, e.do("GET", "/api/v1/docs/assets/"+a, nil, nil).Code, a)
	}
	require.Equal(t, 404, e.do("GET", "/api/v1/docs/assets/secret.txt", nil, nil).Code)
}

func TestUnifiedErrorFormat(t *testing.T) {
	e := newEnv(t)
	r := e.do("GET", "/api/v1/users", nil, map[string]string{"X-Request-ID": "req-abc"})
	require.Equal(t, 401, r.Code)
	require.Equal(t, "req-abc", r.Header().Get("X-Request-ID"))
	body := r.json()["error"].(map[string]any)
	require.Equal(t, "UNAUTHORIZED", body["code"])
	require.Equal(t, "req-abc", body["request_id"])
	require.NotEmpty(t, body["message"])

	require.Equal(t, "NOT_FOUND", e.do("GET", "/api/v1/nope", nil, nil).errCode())
	require.Equal(t, "METHOD_NOT_ALLOWED", e.do("PUT", "/api/v1/health", nil, nil).errCode())
	require.Equal(t, "UNAUTHORIZED", e.do("GET", "/api/v1/users", nil, bearer("garbage")).errCode())
	require.Equal(t, "UNAUTHORIZED", e.do("GET", "/api/v1/users", nil, map[string]string{"X-API-Key": "esk_bad"}).errCode())
}

func TestLoginRefreshLogoutFlow(t *testing.T) {
	e := newEnv(t)

	require.Equal(t, "INVALID_CREDENTIALS", e.do("POST", "/api/v1/auth/login", map[string]string{"email": "admin@example.com", "password": "wrong"}, nil).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("POST", "/api/v1/auth/login", map[string]string{"email": "x", "password": ""}, nil).errCode())
	require.Equal(t, "BAD_REQUEST", e.do("POST", "/api/v1/auth/login", nil, nil).errCode())

	tok, cookie := e.login("admin@example.com", adminPass)
	require.NotNil(t, cookie)
	require.True(t, cookie.HttpOnly)
	require.Equal(t, http.SameSiteStrictMode, cookie.SameSite)
	require.Equal(t, "/api/v1/auth", cookie.Path)

	me := e.do("GET", "/api/v1/auth/me", nil, bearer(tok))
	require.Equal(t, 200, me.Code)
	require.Equal(t, "admin@example.com", me.json()["email"])
	require.Contains(t, me.json()["roles"], "admin")

	// refresh via cookie only
	req := httptest.NewRequest("POST", "/api/v1/auth/refresh", nil)
	req.RemoteAddr = "192.0.2.1:1"
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	var next *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "refresh_token" {
			next = c
		}
	}
	require.NotNil(t, next)
	require.NotEqual(t, cookie.Value, next.Value)

	// reusing the rotated cookie fails and clears the cookie
	req = httptest.NewRequest("POST", "/api/v1/auth/refresh", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	require.Equal(t, 401, rec.Code)
	require.Equal(t, "INVALID_REFRESH_TOKEN", resp{rec, t}.errCode())
	require.Equal(t, "INVALID_REFRESH_TOKEN", e.do("POST", "/api/v1/auth/refresh", nil, nil).errCode())

	// logout revokes the session immediately
	require.Equal(t, 204, e.do("POST", "/api/v1/auth/logout", nil, bearer(tok)).Code)
	require.Equal(t, 401, e.do("GET", "/api/v1/auth/me", nil, bearer(tok)).Code)

	tok2, _ := e.login("admin@example.com", adminPass)
	tok3, _ := e.login("admin@example.com", adminPass)
	require.Equal(t, 204, e.do("POST", "/api/v1/auth/logout-all", nil, bearer(tok2)).Code)
	require.Equal(t, 401, e.do("GET", "/api/v1/auth/me", nil, bearer(tok3)).Code)
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t) // 5 attempts per minute per email/IP
	codes := []int{}
	for i := 0; i < 7; i++ {
		r := e.do("POST", "/api/v1/auth/login", map[string]string{"email": "admin@example.com", "password": "bad"}, nil)
		codes = append(codes, r.Code)
		if r.Code == 429 {
			require.NotEmpty(t, r.Header().Get("Retry-After"))
			require.Equal(t, "RATE_LIMITED", r.errCode())
		}
	}
	require.Equal(t, []int{401, 401, 401, 401, 401, 429, 429}, codes)
	// even the correct password is throttled
	r := e.do("POST", "/api/v1/auth/login", map[string]string{"email": "admin@example.com", "password": adminPass}, nil)
	require.Equal(t, 429, r.Code)
}

func TestGlobalAndPrincipalRateLimit(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.RateLimitPerMin = 4 })
	n429 := 0
	for i := 0; i < 8; i++ {
		if e.do("GET", "/api/v1/health", nil, nil).Code == 429 {
			n429++
		}
	}
	require.Equal(t, 4, n429, "anonymous traffic is limited per IP")
}

func TestUsersCRUDAndRBAC(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.login("admin@example.com", adminPass)
	H := bearer(admin)

	r := e.do("POST", "/api/v1/users", map[string]any{"full_name": "Vera Viewer", "email": "vera@example.com", "password": "viewer-pass-123", "roles": []string{"viewer"}}, H)
	require.Equal(t, 201, r.Code, r.Body.String())
	vid := r.json()["id"].(string)
	require.NotContains(t, r.Body.String(), "password")

	require.Equal(t, "EMAIL_TAKEN", e.do("POST", "/api/v1/users", map[string]any{"full_name": "X", "email": "VERA@example.com", "password": "viewer-pass-123"}, H).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("POST", "/api/v1/users", map[string]any{"full_name": "", "email": "bad", "password": "1"}, H).errCode())
	require.Equal(t, "BAD_REQUEST", e.do("POST", "/api/v1/users", map[string]any{"unknown_field": 1}, H).errCode())

	list := e.do("GET", "/api/v1/users?q=vera&limit=5", nil, H)
	require.Equal(t, 200, list.Code)
	require.EqualValues(t, 1, list.json()["total"])
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/users?limit=1000", nil, H).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/users?status=zzz", nil, H).errCode())

	require.Equal(t, 200, e.do("GET", "/api/v1/users/"+vid, nil, H).Code)
	require.Equal(t, "USER_NOT_FOUND", e.do("GET", "/api/v1/users/6f1b6f0e-0000-4000-8000-000000000001", nil, H).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/users/not-a-uuid", nil, H).errCode())
	require.Equal(t, 200, e.do("GET", "/api/v1/users/"+vid+"/services", nil, H).Code)

	// viewer can read but not write
	viewer, _ := e.login("vera@example.com", "viewer-pass-123")
	V := bearer(viewer)
	require.Equal(t, 200, e.do("GET", "/api/v1/users", nil, V).Code)
	require.Equal(t, "FORBIDDEN", e.do("POST", "/api/v1/users", map[string]any{"full_name": "X", "email": "x@example.com", "password": "viewer-pass-123"}, V).errCode())
	require.Equal(t, "FORBIDDEN", e.do("PATCH", "/api/v1/users/"+vid, map[string]any{"full_name": "Hacked"}, V).errCode())
	require.Equal(t, "FORBIDDEN", e.do("POST", "/api/v1/users/"+vid+"/roles", map[string]any{"roles": []string{"admin"}}, V).errCode())
	require.Equal(t, "FORBIDDEN", e.do("GET", "/api/v1/api-clients", nil, V).errCode())
	require.Equal(t, "FORBIDDEN", e.do("GET", "/api/v1/logs/audit", nil, V).errCode())

	// promote: permissions take effect on the very next request, without re-login
	r = e.do("POST", "/api/v1/users/"+vid+"/roles", map[string]any{"roles": []string{"operator"}}, H)
	require.Equal(t, 200, r.Code, r.Body.String())
	require.Equal(t, 200, e.do("GET", "/api/v1/logs/audit", nil, V).Code)
	require.Equal(t, "FORBIDDEN", e.do("POST", "/api/v1/users", map[string]any{"full_name": "X", "email": "x@example.com", "password": "viewer-pass-123"}, V).errCode())

	// disabling kills the session and blocks login
	r = e.do("PATCH", "/api/v1/users/"+vid, map[string]any{"status": "disabled"}, H)
	require.Equal(t, 200, r.Code, r.Body.String())
	require.Equal(t, 401, e.do("GET", "/api/v1/users", nil, V).Code)
	require.Equal(t, "ACCOUNT_DISABLED", e.do("POST", "/api/v1/auth/login", map[string]string{"email": "vera@example.com", "password": "viewer-pass-123"}, nil).errCode())

	// the admin cannot lock themselves out
	me := e.do("GET", "/api/v1/auth/me", nil, H).json()["id"].(string)
	require.Equal(t, "SELF_DISABLE", e.do("PATCH", "/api/v1/users/"+me, map[string]any{"status": "disabled"}, H).errCode())
	require.Equal(t, "LAST_ADMIN", e.do("POST", "/api/v1/users/"+me+"/roles", map[string]any{"roles": []string{"viewer"}}, H).errCode())
}

func TestRolesAndPermissions(t *testing.T) {
	e := newEnv(t)
	H := bearer(func() string { t, _ := e.login("admin@example.com", adminPass); return t }())
	r := e.do("GET", "/api/v1/roles", nil, H)
	require.Equal(t, 200, r.Code)
	names := []string{}
	for _, it := range r.json()["items"].([]any) {
		names = append(names, it.(map[string]any)["name"].(string))
	}
	require.Equal(t, []string{"admin", "operator", "viewer"}, names)
	p := e.do("GET", "/api/v1/permissions", nil, H)
	require.Equal(t, 200, p.Code)
	require.GreaterOrEqual(t, len(p.json()["items"].([]any)), 9)
}

func TestAPIClientsAndKeyAuth(t *testing.T) {
	e := newEnv(t)
	tok, _ := e.login("admin@example.com", adminPass)
	H := bearer(tok)

	require.Equal(t, "VALIDATION_ERROR", e.do("POST", "/api/v1/api-clients", map[string]any{"name": "", "scopes": []string{}}, H).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("POST", "/api/v1/api-clients", map[string]any{"name": "x", "scopes": []string{"nope:nope"}}, H).errCode())

	r := e.do("POST", "/api/v1/api-clients", map[string]any{"name": "billing", "scopes": []string{"organizations:read"}, "rate_limit": 4}, H)
	require.Equal(t, 201, r.Code, r.Body.String())
	key := r.json()["api_key"].(string)
	id := r.json()["id"].(string)
	require.True(t, strings.HasPrefix(key, "esk_"))
	require.Equal(t, "no-store", r.Header().Get("Cache-Control"))

	// the key is never returned again
	l := e.do("GET", "/api/v1/api-clients", nil, H)
	require.Equal(t, 200, l.Code)
	require.NotContains(t, l.Body.String(), key)
	require.Contains(t, l.Body.String(), key[:8])

	K := map[string]string{"X-API-Key": key}
	require.Equal(t, 200, e.do("GET", "/api/v1/organizations", nil, K).Code)
	require.Equal(t, "FORBIDDEN", e.do("GET", "/api/v1/users", nil, K).errCode(), "scopes are enforced")
	require.Equal(t, "FORBIDDEN", e.do("POST", "/api/v1/organizations", map[string]any{"name": "X"}, K).errCode())
	require.Equal(t, "FORBIDDEN", e.do("GET", "/api/v1/auth/me", nil, K).errCode(), "session endpoints are user-only")

	// per-client rate limit (4/min): 4 requests used above → next is limited
	require.Equal(t, 429, e.do("GET", "/api/v1/organizations", nil, K).Code)

	require.Equal(t, 204, e.do("DELETE", "/api/v1/api-clients/"+id, nil, H).Code)
	require.Equal(t, "API_CLIENT_NOT_FOUND", e.do("DELETE", "/api/v1/api-clients/"+id, nil, H).errCode())
	require.Equal(t, 401, e.do("GET", "/api/v1/organizations", nil, K).Code, "revoked key stops working")
}

func TestOrganizations(t *testing.T) {
	e := newEnv(t)
	tok, _ := e.login("admin@example.com", adminPass)
	H := bearer(tok)

	r := e.do("POST", "/api/v1/organizations", map[string]any{"name": " Acme Co ", "domain": "ACME.com"}, H)
	require.Equal(t, 201, r.Code, r.Body.String())
	id := r.json()["id"].(string)
	require.Equal(t, "Acme Co", r.json()["name"])
	require.Equal(t, "acme.com", r.json()["domain"])

	require.Equal(t, "ORGANIZATION_EXISTS", e.do("POST", "/api/v1/organizations", map[string]any{"name": "acme co"}, H).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("POST", "/api/v1/organizations", map[string]any{"name": "B", "domain": "not a domain"}, H).errCode())

	require.Equal(t, 200, e.do("GET", "/api/v1/organizations/"+id, nil, H).Code)
	require.Equal(t, "ORGANIZATION_NOT_FOUND", e.do("GET", "/api/v1/organizations/6f1b6f0e-0000-4000-8000-000000000001", nil, H).errCode())

	u := e.do("PATCH", "/api/v1/organizations/"+id, map[string]any{"name": "Acme International", "domain": ""}, H)
	require.Equal(t, 200, u.Code, u.Body.String())
	require.Equal(t, "Acme International", u.json()["name"])
	require.Equal(t, "", u.json()["domain"])
	require.Equal(t, "ORGANIZATION_NOT_FOUND", e.do("PATCH", "/api/v1/organizations/6f1b6f0e-0000-4000-8000-000000000001", map[string]any{"name": "Z"}, H).errCode())

	l := e.do("GET", "/api/v1/organizations?q=international", nil, H)
	require.EqualValues(t, 1, l.json()["total"])
}

func TestAuditAndRequestLogs(t *testing.T) {
	e := newEnv(t)
	tok, _ := e.login("admin@example.com", adminPass)
	H := bearer(tok)
	e.do("POST", "/api/v1/users", map[string]any{"full_name": "L", "email": "l@example.com", "password": "log-pass-123456"}, H)
	e.do("POST", "/api/v1/organizations", map[string]any{"name": "AuditOrg"}, H)
	e.do("GET", "/api/v1/users/6f1b6f0e-0000-4000-8000-000000000001", nil, H) // a 404

	a := e.do("GET", "/api/v1/logs/audit?entity=user&action=user.create", nil, H)
	require.Equal(t, 200, a.Code, a.Body.String())
	items := a.json()["items"].([]any)
	require.Len(t, items, 2, "bootstrap admin (system) + the user created through the API")
	entry := items[0].(map[string]any) // newest first
	require.Equal(t, "user", entry["actor_type"])
	require.Equal(t, "system", items[1].(map[string]any)["actor_type"])
	require.NotEmpty(t, entry["actor_id"])
	require.NotEmpty(t, entry["request_id"])
	require.NotContains(t, a.Body.String(), "log-pass-123456")
	require.NotContains(t, a.Body.String(), "argon2")

	all := e.do("GET", "/api/v1/logs/audit?limit=100", nil, H).Body.String()
	for _, act := range []string{"auth.login", "organization.create"} {
		require.Contains(t, all, act)
	}
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/logs/audit?actor_id=zzz", nil, H).errCode())

	e.reqLogs.Close() // flush the async writer
	rl := e.do("GET", "/api/v1/logs/requests?status_min=400&limit=100", nil, H)
	require.Equal(t, 200, rl.Code, rl.Body.String())
	require.Contains(t, rl.Body.String(), `"/api/v1/users/{id}"`, "route pattern is logged, not the raw path with ids")
	require.NotContains(t, rl.Body.String(), "6f1b6f0e")
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/logs/requests?status_min=5", nil, H).errCode())
}

func TestOperationsEndpoints(t *testing.T) {
	e := newEnv(t)
	tok, _ := e.login("admin@example.com", adminPass)
	H := bearer(tok)
	l := e.do("GET", "/api/v1/operations", nil, H)
	require.Equal(t, 200, l.Code)
	require.EqualValues(t, 0, l.json()["total"])
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/operations?status=bogus", nil, H).errCode())
	require.Equal(t, "OPERATION_NOT_FOUND", e.do("GET", "/api/v1/operations/6f1b6f0e-0000-4000-8000-000000000001", nil, H).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/operations/xyz", nil, H).errCode())
}

func TestCORSAndSecurityHeaders(t *testing.T) {
	e := newEnv(t)
	r := e.do("OPTIONS", "/api/v1/users", nil, map[string]string{"Origin": "http://panel.test", "Access-Control-Request-Method": "GET"})
	require.Equal(t, 204, r.Code)
	require.Equal(t, "http://panel.test", r.Header().Get("Access-Control-Allow-Origin"))
	h := e.do("GET", "/api/v1/health", nil, nil)
	require.Equal(t, "nosniff", h.Header().Get("X-Content-Type-Options"))
	require.Equal(t, "DENY", h.Header().Get("X-Frame-Options"))
}

func TestDevicesAPI(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.login("admin@example.com", adminPass)
	A := bearer(admin)

	r := e.do("POST", "/api/v1/devices", map[string]any{"name": "Tehran-1", "model": "GoIP-4", "serial": "SN1", "adapter": "mock",
		"host": "10.9.0.1", "port": 80, "username": "admin", "password": "mock-pass"}, A)
	require.Equal(t, 201, r.Code, r.Body.String())
	id := r.json()["id"].(string)
	require.NotContains(t, r.Body.String(), "mock-pass")
	require.NotContains(t, r.Body.String(), "credentials")

	require.Equal(t, "DEVICE_EXISTS", e.do("POST", "/api/v1/devices", map[string]any{"name": "tehran-1", "adapter": "mock", "host": "10.9.0.2", "port": 80}, A).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("POST", "/api/v1/devices", map[string]any{"name": "x", "adapter": "goip", "host": "h", "port": 80}, A).errCode())
	require.Equal(t, "BAD_REQUEST", e.do("POST", "/api/v1/devices", map[string]any{"name": "x", "bogus": 1}, A).errCode())

	// manual sync: idempotent
	hdr := map[string]string{"Authorization": "Bearer " + admin, "Idempotency-Key": "sync-abc"}
	s1 := e.do("POST", "/api/v1/devices/"+id+"/sync", nil, hdr)
	require.Equal(t, 200, s1.Code, s1.Body.String())
	op := s1.json()["operation"].(map[string]any)
	require.Equal(t, "succeeded", op["status"])
	require.Equal(t, false, s1.json()["replayed"])
	s2 := e.do("POST", "/api/v1/devices/"+id+"/sync", nil, hdr)
	require.Equal(t, true, s2.json()["replayed"])
	require.Equal(t, op["id"], s2.json()["operation"].(map[string]any)["id"])
	require.Equal(t, 2, e.mock.Calls("10.9.0.1"))

	other := e.do("POST", "/api/v1/devices", map[string]any{"name": "Other", "adapter": "mock", "host": "10.9.0.3", "port": 80, "password": "mock-pass"}, A)
	oid := other.json()["id"].(string)
	hdr2 := map[string]string{"Authorization": "Bearer " + admin, "Idempotency-Key": "sync-abc"}
	require.Equal(t, "IDEMPOTENCY_KEY_REUSED", e.do("POST", "/api/v1/devices/"+oid+"/sync", nil, hdr2).errCode())
	ops := e.do("GET", "/api/v1/operations?kind=device.sync", nil, A)
	require.EqualValues(t, 1, ops.json()["total"])

	st := e.do("GET", "/api/v1/devices/"+id+"/status", nil, A)
	require.Equal(t, 200, st.Code)
	require.Equal(t, "online", st.json()["device"].(map[string]any)["status"])
	require.EqualValues(t, 4, st.json()["ports"].(map[string]any)["total"])
	pr := e.do("GET", "/api/v1/devices/"+id+"/ports", nil, A)
	require.Len(t, pr.json()["items"], 4)

	// outage → events
	e.mock.SetError("10.9.0.1", devices.ErrUnreachable)
	for i := 0; i < 3; i++ {
		e.do("POST", "/api/v1/devices/"+id+"/sync", nil, A)
	}
	ev := e.do("GET", "/api/v1/devices/"+id+"/events?severity=error", nil, A)
	require.Equal(t, 200, ev.Code)
	require.EqualValues(t, 1, ev.json()["total"])
	require.Equal(t, "device.offline", ev.json()["items"].([]any)[0].(map[string]any)["type"])
	failed := e.do("POST", "/api/v1/devices/"+id+"/sync", nil, A)
	require.Equal(t, 200, failed.Code)
	require.Equal(t, "failed", failed.json()["operation"].(map[string]any)["status"])
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/devices/"+id+"/events?severity=bad", nil, A).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/devices?status=bad", nil, A).errCode())
	require.EqualValues(t, 1, e.do("GET", "/api/v1/devices?status=offline", nil, A).json()["total"])

	// RBAC: viewers see devices but never addresses; they cannot change anything
	e.do("POST", "/api/v1/users", map[string]any{"full_name": "V", "email": "v@example.com", "password": "viewer-pass-123", "roles": []string{"viewer"}}, A)
	V := bearer(func() string { t, _ := e.login("v@example.com", "viewer-pass-123"); return t }())
	vl := e.do("GET", "/api/v1/devices", nil, V)
	require.Equal(t, 200, vl.Code)
	require.NotContains(t, vl.Body.String(), "10.9.0.1")
	require.NotContains(t, vl.Body.String(), `"host"`)
	vg := e.do("GET", "/api/v1/devices/"+id, nil, V)
	require.Equal(t, 200, vg.Code)
	require.NotContains(t, vg.Body.String(), "10.9.0.1")
	require.Equal(t, 200, e.do("GET", "/api/v1/devices/"+id+"/status", nil, V).Code)
	require.NotContains(t, e.do("GET", "/api/v1/devices/"+id+"/status", nil, V).Body.String(), "10.9.0.1")
	for _, c := range []struct{ m, p string }{{"POST", "/api/v1/devices"}, {"PATCH", "/api/v1/devices/" + id}, {"DELETE", "/api/v1/devices/" + id}, {"POST", "/api/v1/devices/" + id + "/sync"}} {
		require.Equal(t, "FORBIDDEN", e.do(c.m, c.p, map[string]any{}, V).errCode(), c.m+" "+c.p)
	}
	// admin sees the address
	require.Contains(t, e.do("GET", "/api/v1/devices/"+id, nil, A).Body.String(), "10.9.0.1")

	// API key with read-only scope: no address
	k := e.do("POST", "/api/v1/api-clients", map[string]any{"name": "mon", "scopes": []string{"devices:read"}}, A).json()["api_key"].(string)
	kr := e.do("GET", "/api/v1/devices/"+id, nil, map[string]string{"X-API-Key": k})
	require.Equal(t, 200, kr.Code)
	require.NotContains(t, kr.Body.String(), "10.9.0.1")

	u := e.do("PATCH", "/api/v1/devices/"+id, map[string]any{"name": "Tehran-main"}, A)
	require.Equal(t, 200, u.Code, u.Body.String())
	require.Equal(t, "Tehran-main", u.json()["name"])
	require.Equal(t, 204, e.do("DELETE", "/api/v1/devices/"+id, nil, A).Code)
	require.Equal(t, "DEVICE_NOT_FOUND", e.do("GET", "/api/v1/devices/"+id, nil, A).errCode())
	require.Equal(t, "DEVICE_NOT_FOUND", e.do("POST", "/api/v1/devices/"+id+"/sync", nil, A).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/devices/zzz", nil, A).errCode())

	audit := e.do("GET", "/api/v1/logs/audit?entity=device&limit=100", nil, A).Body.String()
	for _, a := range []string{"device.create", "device.update", "device.delete", "device.sync"} {
		require.Contains(t, audit, a)
	}
	require.NotContains(t, audit, "mock-pass")
}

func TestOperatorsLinesAndESimAPI(t *testing.T) {
	e := newEnv(t)
	admin, _ := e.login("admin@example.com", adminPass)
	A := bearer(admin)

	// operators
	r := e.do("POST", "/api/v1/operators", map[string]any{"name": "MCI", "country": "ir", "mcc_mnc": "432-11"}, A)
	require.Equal(t, 201, r.Code, r.Body.String())
	opID := r.json()["id"].(string)
	require.Equal(t, "IR", r.json()["country"])
	require.Equal(t, "43211", r.json()["mcc_mnc"])
	require.Equal(t, "OPERATOR_EXISTS", e.do("POST", "/api/v1/operators", map[string]any{"name": "mci"}, A).errCode())
	require.Equal(t, "OPERATOR_EXISTS", e.do("POST", "/api/v1/operators", map[string]any{"name": "Other", "mcc_mnc": "43211"}, A).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("POST", "/api/v1/operators", map[string]any{"name": "X", "country": "IRN", "mcc_mnc": "12"}, A).errCode())
	u := e.do("PATCH", "/api/v1/operators/"+opID, map[string]any{"name": "Hamrah-e Aval"}, A)
	require.Equal(t, 200, u.Code)
	require.Equal(t, "43211", u.json()["mcc_mnc"], "untouched fields stay")
	require.Equal(t, "OPERATOR_NOT_FOUND", e.do("GET", "/api/v1/operators/6f1b6f0e-0000-4000-8000-000000000001", nil, A).errCode())
	require.EqualValues(t, 1, e.do("GET", "/api/v1/operators?q=aval", nil, A).json()["total"])

	// lines
	l := e.do("POST", "/api/v1/lines", map[string]any{"msisdn": "+98 912 111 2233", "type": "physical", "status": "active", "operator_id": opID,
		"expires_at": time.Now().Add(5 * 24 * time.Hour).Format(time.RFC3339)}, A)
	require.Equal(t, 201, l.Code, l.Body.String())
	lineID := l.json()["id"].(string)
	require.Equal(t, "+989121112233", l.json()["msisdn"])
	require.Equal(t, "LINE_EXISTS", e.do("POST", "/api/v1/lines", map[string]any{"msisdn": "+989121112233", "type": "physical"}, A).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("POST", "/api/v1/lines", map[string]any{"msisdn": "0912", "type": "sim"}, A).errCode())
	require.Equal(t, "BAD_REQUEST", e.do("POST", "/api/v1/lines", map[string]any{"msisdn": "+989121112233", "type": "physical", "nope": 1}, A).errCode())

	exp := e.do("GET", "/api/v1/lines?expiring_days=7", nil, A)
	require.EqualValues(t, 1, exp.json()["total"])
	require.Equal(t, "Hamrah-e Aval", exp.json()["items"].([]any)[0].(map[string]any)["operator_name"])
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/lines?expiring_days=0", nil, A).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/lines?status=x", nil, A).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/lines?operator_id=zzz", nil, A).errCode())

	// assign to a user and a device port (ports are known after a device sync)
	uid := e.do("GET", "/api/v1/auth/me", nil, A).json()["id"].(string)
	dev := e.do("POST", "/api/v1/devices", map[string]any{"name": "GW", "adapter": "mock", "host": "10.7.0.1", "port": 80, "password": "mock-pass"}, A).json()["id"].(string)
	require.Equal(t, "VALIDATION_ERROR", e.do("PATCH", "/api/v1/lines/"+lineID, map[string]any{"port": map[string]any{"device_id": dev, "port_no": 1}}, A).errCode(), "ports unknown before sync")
	e.do("POST", "/api/v1/devices/"+dev+"/sync", nil, A)
	p := e.do("PATCH", "/api/v1/lines/"+lineID, map[string]any{"assigned_user_id": uid, "port": map[string]any{"device_id": dev, "port_no": 1}}, A)
	require.Equal(t, 200, p.Code, p.Body.String())
	require.Equal(t, uid, p.json()["assigned_user_id"])
	require.EqualValues(t, 1, p.json()["port"].(map[string]any)["port_no"])
	ports := e.do("GET", "/api/v1/devices/"+dev+"/ports", nil, A).json()["items"].([]any)
	require.Equal(t, lineID, ports[0].(map[string]any)["line_id"])

	l2 := e.do("POST", "/api/v1/lines", map[string]any{"msisdn": "+989129998877", "type": "physical"}, A).json()["id"].(string)
	require.Equal(t, "PORT_OCCUPIED", e.do("PATCH", "/api/v1/lines/"+l2, map[string]any{"port": map[string]any{"device_id": dev, "port_no": 1}}, A).errCode())
	clr := e.do("PATCH", "/api/v1/lines/"+lineID, json.RawMessage(`{"port":null,"expires_at":null}`), A)
	require.Equal(t, 200, clr.Code, clr.Body.String())
	require.Nil(t, clr.json()["port"])
	require.Nil(t, clr.json()["expires_at"])
	require.Equal(t, "LINE_NOT_FOUND", e.do("GET", "/api/v1/lines/6f1b6f0e-0000-4000-8000-000000000001", nil, A).errCode())
	require.Equal(t, "LINE_NOT_ESIM", e.do("POST", "/api/v1/lines/"+lineID+"/sync", nil, A).errCode())

	// eSIM line + profile + sync
	es := e.do("POST", "/api/v1/lines", map[string]any{"iccid": "89980000000000000077", "type": "esim", "provider": "mock", "provider_ref": "p-77"}, A)
	require.Equal(t, 201, es.Code, es.Body.String())
	esLine := es.json()["id"].(string)
	profID := es.json()["esim_profile_id"].(string)
	e.esim.Set("p-77", lines.ProfileInfo{State: lines.StateActive, Usage: &lines.Usage{UsedBytes: 42}})
	hdr := map[string]string{"Authorization": "Bearer " + admin, "Idempotency-Key": "es-1"}
	s1 := e.do("POST", "/api/v1/esim/profiles/"+profID+"/sync", nil, hdr)
	require.Equal(t, 200, s1.Code, s1.Body.String())
	require.Equal(t, "succeeded", s1.json()["operation"].(map[string]any)["status"])
	s2 := e.do("POST", "/api/v1/lines/"+esLine+"/sync", nil, hdr)
	require.Equal(t, true, s2.json()["replayed"], "same key, same target => replay")
	require.Equal(t, 1, e.esim.Calls("p-77"))
	require.Equal(t, "active", e.do("GET", "/api/v1/lines/"+esLine, nil, A).json()["status"])
	pr := e.do("GET", "/api/v1/esim/profiles/"+profID, nil, A)
	require.Equal(t, 200, pr.Code)
	require.Equal(t, "active", pr.json()["state"])
	require.EqualValues(t, 42, pr.json()["usage"].(map[string]any)["used_bytes"])
	require.EqualValues(t, 1, e.do("GET", "/api/v1/esim/profiles?state=active", nil, A).json()["total"])
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/esim/profiles?state=x", nil, A).errCode())
	require.Equal(t, "ESIM_PROFILE_NOT_FOUND", e.do("GET", "/api/v1/esim/profiles/6f1b6f0e-0000-4000-8000-000000000001", nil, A).errCode())
	e.esim.SetError("p-77", lines.ErrProviderUnavailable)
	f := e.do("POST", "/api/v1/esim/profiles/"+profID+"/sync", nil, A)
	require.Equal(t, 200, f.Code)
	require.Equal(t, "failed", f.json()["operation"].(map[string]any)["status"])

	// RBAC
	e.do("POST", "/api/v1/users", map[string]any{"full_name": "V", "email": "v@example.com", "password": "viewer-pass-123", "roles": []string{"viewer"}}, A)
	V := bearer(func() string { t, _ := e.login("v@example.com", "viewer-pass-123"); return t }())
	for _, p := range []string{"/api/v1/lines", "/api/v1/operators", "/api/v1/esim/profiles", "/api/v1/lines/" + lineID} {
		require.Equal(t, 200, e.do("GET", p, nil, V).Code, p)
	}
	for _, c := range []struct{ m, p string }{{"POST", "/api/v1/lines"}, {"PATCH", "/api/v1/lines/" + lineID}, {"POST", "/api/v1/lines/" + esLine + "/sync"},
		{"POST", "/api/v1/operators"}, {"PATCH", "/api/v1/operators/" + opID}, {"POST", "/api/v1/esim/profiles/" + profID + "/sync"}} {
		require.Equal(t, "FORBIDDEN", e.do(c.m, c.p, map[string]any{}, V).errCode(), c.m+" "+c.p)
	}
	audit := e.do("GET", "/api/v1/logs/audit?limit=100", nil, A).Body.String()
	for _, a := range []string{"operator.create", "line.create", "line.update", "esim.sync"} {
		require.Contains(t, audit, a)
	}
}

func TestEmailAPI(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.WorkspaceDomain = "corp.example" })
	admin, _ := e.login("admin@example.com", adminPass)
	A := bearer(admin)

	r := e.do("POST", "/api/v1/email/accounts", map[string]any{"first_name": "Ali", "last_name": "Rezaei", "email": "Ali@corp.example"}, A)
	require.Equal(t, 201, r.Code, r.Body.String())
	require.Equal(t, "no-store", r.Header().Get("Cache-Control"))
	body := r.json()
	pw := body["initial_password"].(string)
	require.Len(t, pw, 20)
	acc := body["account"].(map[string]any)
	id := acc["id"].(string)
	require.Equal(t, "ali@corp.example", acc["email"])
	require.Equal(t, "active", acc["status"])
	require.NotContains(t, e.do("GET", "/api/v1/email/accounts/"+id, nil, A).Body.String(), pw)

	require.Equal(t, "EMAIL_EXISTS", e.do("POST", "/api/v1/email/accounts", map[string]any{"first_name": "A", "last_name": "B", "email": "ali@corp.example"}, A).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("POST", "/api/v1/email/accounts", map[string]any{"first_name": "A", "last_name": "B", "email": "x@other.com"}, A).errCode())
	require.Equal(t, "BAD_REQUEST", e.do("POST", "/api/v1/email/accounts", map[string]any{"nope": 1}, A).errCode())

	// provider failure: HTTP 200 with a failed operation and no password
	e.mail.FailAlways("CreateUser", email.ErrAuth)
	f := e.do("POST", "/api/v1/email/accounts", map[string]any{"first_name": "B", "last_name": "B", "email": "b@corp.example"}, A)
	require.Equal(t, 200, f.Code)
	require.Equal(t, "failed", f.json()["operation"].(map[string]any)["status"])
	require.NotContains(t, f.json(), "initial_password")
	e.mail.FailAlways("CreateUser", nil)

	// suspend / activate with idempotency
	hdr := map[string]string{"Authorization": "Bearer " + admin, "Idempotency-Key": "sus-1"}
	s := e.do("POST", "/api/v1/email/accounts/"+id+"/suspend", nil, hdr)
	require.Equal(t, 200, s.Code, s.Body.String())
	require.Equal(t, "succeeded", s.json()["operation"].(map[string]any)["status"])
	require.Equal(t, "suspended", e.do("GET", "/api/v1/email/accounts/"+id, nil, A).json()["status"])
	require.Equal(t, true, e.do("POST", "/api/v1/email/accounts/"+id+"/suspend", nil, hdr).json()["replayed"])
	require.Equal(t, 1, e.mail.Calls("SetSuspended"))
	require.Equal(t, "succeeded", e.do("POST", "/api/v1/email/accounts/"+id+"/activate", nil, A).json()["operation"].(map[string]any)["status"])
	require.Equal(t, "EMAIL_ACCOUNT_NOT_FOUND", e.do("POST", "/api/v1/email/accounts/6f1b6f0e-0000-4000-8000-000000000001/suspend", nil, A).errCode())

	// PATCH
	p := e.do("PATCH", "/api/v1/email/accounts/"+id, map[string]any{"first_name": "Reza"}, A)
	require.Equal(t, 200, p.Code, p.Body.String())
	require.Equal(t, "Reza", p.json()["first_name"])
	require.Equal(t, "VALIDATION_ERROR", e.do("PATCH", "/api/v1/email/accounts/"+id, map[string]any{"organization_id": "6f1b6f0e-0000-4000-8000-000000000001"}, A).errCode())

	// sync imports an account created in the provider console
	e.mail.Seed("console@corp.example", "Con", "Sole", false)
	sy := e.do("POST", "/api/v1/email/sync", nil, A)
	require.Equal(t, 200, sy.Code, sy.Body.String())
	require.Equal(t, "succeeded", sy.json()["operation"].(map[string]any)["status"])
	require.EqualValues(t, 2, e.do("GET", "/api/v1/email/accounts", nil, A).json()["total"])
	require.EqualValues(t, 1, e.do("GET", "/api/v1/email/accounts?q=console", nil, A).json()["total"])
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/email/accounts?status=x", nil, A).errCode())
	require.Equal(t, "VALIDATION_ERROR", e.do("GET", "/api/v1/email/accounts?user_id=zzz", nil, A).errCode())

	// RBAC: a viewer can read but not change anything
	e.do("POST", "/api/v1/users", map[string]any{"full_name": "V", "email": "v@example.com", "password": "viewer-pass-123", "roles": []string{"viewer"}}, A)
	tok, _ := e.login("v@example.com", "viewer-pass-123")
	V := bearer(tok)
	require.Equal(t, 200, e.do("GET", "/api/v1/email/accounts", nil, V).Code)
	require.Equal(t, 200, e.do("GET", "/api/v1/email/accounts/"+id, nil, V).Code)
	for _, c := range []struct{ m, p string }{{"POST", "/api/v1/email/accounts"}, {"PATCH", "/api/v1/email/accounts/" + id},
		{"POST", "/api/v1/email/accounts/" + id + "/suspend"}, {"POST", "/api/v1/email/accounts/" + id + "/activate"}, {"POST", "/api/v1/email/sync"}} {
		require.Equal(t, "FORBIDDEN", e.do(c.m, c.p, map[string]any{}, V).errCode(), c.m+" "+c.p)
	}

	audit := e.do("GET", "/api/v1/logs/audit?limit=100", nil, A).Body.String()
	for _, a := range []string{"email.create", "email.create_failed", "email.suspend", "email.activate", "email.update", "email.sync"} {
		require.Contains(t, audit, a)
	}
	require.NotContains(t, audit, pw)
}
