// Command api runs the HTTP API server.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/siavashbnd/esimproduct/backend/internal/app"
	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/auth"
	"github.com/siavashbnd/esimproduct/backend/internal/devices"
	"github.com/siavashbnd/esimproduct/backend/internal/devices/adapter/goip"
	"github.com/siavashbnd/esimproduct/backend/internal/email"
	emailgoogle "github.com/siavashbnd/esimproduct/backend/internal/email/adapter/google"
	"github.com/siavashbnd/esimproduct/backend/internal/lines"
	"github.com/siavashbnd/esimproduct/backend/internal/lines/adapter/esim"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/config"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/crypto"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/db"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/logger"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/middleware"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

// healthcheck probes the local /health endpoint; used by the container HEALTHCHECK
// because the distroless runtime image has no curl.
func healthcheck() int {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := http.Client{Timeout: 3 * time.Second}
	// #nosec G704 -- addr comes from this process's own HTTP_ADDR setting, never from a request
	resp, err := c.Get("http://" + addr + "/health")
	if err != nil || resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := logger.New(os.Stdout, cfg.LogLevel)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := db.Migrate(ctx, cfg.DatabaseURL); err != nil {
		return err
	}
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	reqLog := audit.NewRequestLogWriter(pool, log)
	defer reqLog.Close()

	cipher, err := crypto.New(cfg.MasterKey)
	if err != nil {
		return err
	}
	// The real GoIP adapter needs the vendor documentation (docs/vendor/goip/); until then only the mock exists.
	adapters := devices.Registry{}
	if cfg.EnableMockAdapter {
		adapters["mock"] = goip.NewMock()
	}

	// Same for eSIM: the provider adapter waits for the provider's API documentation (docs/vendor/esim/).
	providers := lines.ProviderRegistry{}
	if cfg.EnableMockAdapter {
		providers["mock"] = esim.NewMock()
	}

	// Same for mail: the Google Workspace adapter waits for the official API reference and credentials (docs/google-setup.md).
	mail := email.ProviderRegistry{}
	if cfg.EnableMockAdapter {
		mail["mock"] = emailgoogle.NewMock()
	}
	if cfg.EmailProvider == "" {
		cfg.EmailProvider = "google_workspace"
		if cfg.EnableMockAdapter {
			cfg.EmailProvider = "mock"
		}
	}

	handler, svcs, err := app.New(app.Deps{Cipher: cipher, Adapters: adapters, ESimProviders: providers, MailProviders: mail,
		Cfg: cfg, Log: log, Pool: pool, Hasher: auth.NewHasher(auth.DefaultHashParams),
		Limiter: middleware.NewLimiter(ctx), ReqLog: reqLog,
	})
	if err != nil {
		return err
	}

	if cfg.AdminEmail != "" && cfg.AdminPassword != "" {
		created, err := svcs.Users.EnsureAdmin(ctx, cfg.AdminEmail, cfg.AdminPassword, cfg.AdminName)
		if err != nil {
			return err
		}
		if created {
			log.Info("bootstrap administrator created", "email", cfg.AdminEmail)
		}
	}

	go svcs.Devices.RunPoller(ctx, cfg.DevicePollInterval)
	go svcs.Lines.RunSync(ctx, cfg.ESimSyncInterval)
	go svcs.Lines.RunMaintenance(ctx, time.Hour)
	go svcs.Email.RunSync(ctx, cfg.EmailSyncInterval)

	srv := &http.Server{
		Addr: cfg.HTTPAddr, Handler: handler,
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("api listening", "addr", cfg.HTTPAddr, "env", cfg.Env)
		errCh <- srv.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		sctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(sctx)
	}
	return nil
}
