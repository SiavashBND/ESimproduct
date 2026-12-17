// Package app wires modules, middleware and routes into the HTTP handler.
package app

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siavashbnd/esimproduct/backend/internal/apiclients"
	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/auth"
	"github.com/siavashbnd/esimproduct/backend/internal/devices"
	"github.com/siavashbnd/esimproduct/backend/internal/docs"
	"github.com/siavashbnd/esimproduct/backend/internal/email"
	"github.com/siavashbnd/esimproduct/backend/internal/lines"
	"github.com/siavashbnd/esimproduct/backend/internal/operations"
	"github.com/siavashbnd/esimproduct/backend/internal/operators"
	"github.com/siavashbnd/esimproduct/backend/internal/organizations"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/config"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/crypto"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/middleware"
	"github.com/siavashbnd/esimproduct/backend/internal/roles"
	"github.com/siavashbnd/esimproduct/backend/internal/users"
)

// Deps are the long-lived dependencies the HTTP layer needs.
type Deps struct {
	Cfg           *config.Config
	Log           *slog.Logger
	Pool          *pgxpool.Pool
	Hasher        *auth.Hasher
	Limiter       *middleware.Limiter
	ReqLog        middleware.RequestSink // may be nil
	Cipher        *crypto.Cipher
	Adapters      devices.Registry       // device adapters by key
	ESimProviders lines.ProviderRegistry // eSIM providers by key
	MailProviders email.ProviderRegistry // directory providers by key
}

// Services exposes constructed services (used by main for bootstrapping).
type Services struct {
	Users   *users.Service
	Auth    *auth.Service
	Devices *devices.Service
	Lines   *lines.Service
	Email   *email.Service
}

// New builds the HTTP handler and the services behind it.
func New(d Deps) (http.Handler, *Services, error) {
	rec := audit.NewRecorder(d.Pool)
	authSvc, err := auth.NewService(d.Pool, d.Hasher, rec, auth.Options{
		JWTSecret: d.Cfg.JWTSecret, AccessTTL: d.Cfg.AccessTTL, RefreshTTL: d.Cfg.RefreshTTL})
	if err != nil {
		return nil, nil, err
	}
	userSvc := users.NewService(d.Pool, d.Hasher, rec)
	devSvc := devices.NewService(d.Pool, d.Cipher, d.Adapters, rec, operations.NewStore(d.Pool),
		devices.Options{OfflineThreshold: d.Cfg.DeviceOfflineAfter, CallTimeout: d.Cfg.DeviceCallTimeout}, d.Log)

	mailSvc := email.NewService(d.Pool, d.MailProviders, rec, operations.NewStore(d.Pool), email.Options{Provider: d.Cfg.EmailProvider,
		Domain: d.Cfg.WorkspaceDomain, CallTimeout: d.Cfg.DeviceCallTimeout}, d.Log)
	lineSvc := lines.NewService(d.Pool, d.ESimProviders, rec, operations.NewStore(d.Pool),
		lines.Options{SyncTimeout: d.Cfg.DeviceCallTimeout, WarnDays: d.Cfg.LineExpiryWarnDays}, d.Log)

	root := chi.NewRouter()
	root.Use(
		middleware.RequestID(d.Cfg.TrustProxy),
		middleware.Recover(d.Log),
		middleware.SecurityHeaders,
		middleware.CORS(d.Cfg.CORSOrigins),
		middleware.Logger(d.Log, d.ReqLog),
		middleware.RateLimit(d.Limiter, d.Cfg.RateLimitPerMin, func(r *http.Request) string {
			return "ip:" + httpx.MetaFrom(r.Context()).IP
		}),
	)
	root.NotFound(httpx.Wrap(func(http.ResponseWriter, *http.Request) error { return httpx.ErrNotFound }))
	root.MethodNotAllowed(httpx.Wrap(func(http.ResponseWriter, *http.Request) error {
		return httpx.NewError(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed")
	}))

	health := func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
	ready := func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := d.Pool.Ping(ctx); err != nil {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	}
	root.Get("/health", health)
	root.Get("/ready", ready)

	authn := authSvc.Authenticate(d.Limiter, d.Cfg.RateLimitPerMin)
	req := auth.Require

	root.Route("/api/v1", func(r chi.Router) {
		r.Get("/health", health)
		r.Get("/ready", ready)
		docs.Routes(r)

		auth.NewHandler(authSvc, d.Limiter, d.Cfg.LoginRateLimitPerMin, d.Cfg.CookieSecure).Routes(r, authn)

		r.Group(func(r chi.Router) {
			r.Use(authn)
			users.NewHandler(userSvc).Routes(r, req("users:read"), req("users:write"))
			roles.NewHandler(d.Pool).Routes(r, req("roles:read"))
			apiclients.NewHandler(d.Pool, rec).Routes(r, req("api_clients:read"), req("api_clients:write"))
			organizations.NewHandler(d.Pool, rec).Routes(r, req("organizations:read"), req("organizations:write"))
			devices.NewHandler(devSvc).Routes(r, req("devices:read"), req("devices:write"))
			operators.NewHandler(d.Pool, rec).Routes(r, req("lines:read"), req("lines:write"))
			lines.NewHandler(lineSvc).Routes(r, req("lines:read"), req("lines:write"))
			email.NewHandler(mailSvc).Routes(r, req("email:read"), req("email:write"))
			audit.NewHandler(d.Pool).Routes(r, req("logs:read"))
			operations.NewHandler(d.Pool).Routes(r, req("operations:read"))
		})
	})
	return root, &Services{Users: userSvc, Auth: authSvc, Devices: devSvc, Lines: lineSvc, Email: mailSvc}, nil
}
