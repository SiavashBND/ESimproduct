// Package config loads and validates runtime configuration from environment variables.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the full runtime configuration of the API process.
type Config struct {
	Env         string // development | production | test
	HTTPAddr    string
	DatabaseURL string
	LogLevel    string

	MasterKey []byte // 32 bytes, AES-256-GCM key for secrets at rest
	JWTSecret []byte // >= 32 bytes, HS256 signing key

	AccessTTL  time.Duration
	RefreshTTL time.Duration

	CookieSecure bool
	TrustProxy   bool // trust X-Forwarded-For (only behind a reverse proxy)
	CORSOrigins  []string

	AdminEmail    string
	AdminPassword string
	AdminName     string

	RateLimitPerMin      int // per IP (anonymous) and per user
	LoginRateLimitPerMin int // per IP and per email on login

	DevicePollInterval time.Duration // 0 disables the background poller
	DeviceOfflineAfter int           // consecutive failed syncs before a device is offline
	DeviceCallTimeout  time.Duration
	ESimSyncInterval   time.Duration // 0 disables scheduled eSIM profile sync
	LineExpiryWarnDays int
	EmailProvider      string        // registry key; empty = mock when ENABLE_MOCK_ADAPTER else google_workspace
	EmailSyncInterval  time.Duration // 0 disables scheduled email sync
	WorkspaceDomain    string        // when set, new addresses must belong to it
	EnableMockAdapter  bool          // register the in-memory GoIP mock (never in production)
}

// Load reads configuration from the process environment.
func Load() (*Config, error) {
	return load(os.Getenv)
}

func load(get func(string) string) (*Config, error) {
	var errs []error
	str := func(key, def string) string {
		if v := strings.TrimSpace(get(key)); v != "" {
			return v
		}
		return def
	}
	dur := func(key string, def time.Duration) time.Duration {
		v := strings.TrimSpace(get(key))
		if v == "" {
			return def
		}
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("%s: invalid duration %q", key, v))
			return def
		}
		return d
	}
	num := func(key string, def int) int {
		v := strings.TrimSpace(get(key))
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			errs = append(errs, fmt.Errorf("%s: invalid positive integer %q", key, v))
			return def
		}
		return n
	}
	boolean := func(key string, def bool) bool {
		v := strings.TrimSpace(get(key))
		if v == "" {
			return def
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: invalid boolean %q", key, v))
			return def
		}
		return b
	}

	c := &Config{
		Env:                  str("APP_ENV", "development"),
		HTTPAddr:             str("HTTP_ADDR", ":8080"),
		DatabaseURL:          str("DATABASE_URL", ""),
		LogLevel:             str("LOG_LEVEL", "info"),
		AccessTTL:            dur("ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTTL:           dur("REFRESH_TOKEN_TTL", 30*24*time.Hour),
		TrustProxy:           boolean("TRUST_PROXY", false),
		AdminEmail:           str("ADMIN_EMAIL", ""),
		AdminPassword:        get("ADMIN_PASSWORD"),
		AdminName:            str("ADMIN_NAME", "Administrator"),
		RateLimitPerMin:      num("RATE_LIMIT_PER_MIN", 300),
		LoginRateLimitPerMin: num("LOGIN_RATE_LIMIT_PER_MIN", 10),
	}
	c.DeviceOfflineAfter = num("DEVICE_OFFLINE_THRESHOLD", 3)
	c.DeviceCallTimeout = dur("DEVICE_CALL_TIMEOUT", 15*time.Second)
	c.DevicePollInterval = 60 * time.Second
	if v := strings.TrimSpace(get("DEVICE_POLL_INTERVAL")); v == "0" {
		c.DevicePollInterval = 0
	} else if v != "" {
		c.DevicePollInterval = dur("DEVICE_POLL_INTERVAL", 60*time.Second)
	}
	c.LineExpiryWarnDays = num("LINE_EXPIRY_WARN_DAYS", 7)
	c.ESimSyncInterval = 15 * time.Minute
	if v := strings.TrimSpace(get("ESIM_SYNC_INTERVAL")); v == "0" {
		c.ESimSyncInterval = 0
	} else if v != "" {
		c.ESimSyncInterval = dur("ESIM_SYNC_INTERVAL", 15*time.Minute)
	}
	c.EmailProvider = strings.TrimSpace(get("EMAIL_PROVIDER"))
	c.WorkspaceDomain = strings.ToLower(strings.TrimSpace(get("WORKSPACE_DOMAIN")))
	c.EmailSyncInterval = 15 * time.Minute
	if v := strings.TrimSpace(get("EMAIL_SYNC_INTERVAL")); v == "0" {
		c.EmailSyncInterval = 0
	} else if v != "" {
		c.EmailSyncInterval = dur("EMAIL_SYNC_INTERVAL", 15*time.Minute)
	}
	c.CookieSecure = boolean("COOKIE_SECURE", c.Env == "production")
	c.EnableMockAdapter = boolean("ENABLE_MOCK_ADAPTER", c.Env != "production")
	for _, o := range strings.Split(get("CORS_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.CORSOrigins = append(c.CORSOrigins, o)
		}
	}

	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if mk := strings.TrimSpace(get("MASTER_KEY")); mk == "" {
		errs = append(errs, errors.New("MASTER_KEY is required (base64 of 32 random bytes)"))
	} else if key, err := base64.StdEncoding.DecodeString(mk); err != nil || len(key) != 32 {
		errs = append(errs, errors.New("MASTER_KEY must be base64 of exactly 32 bytes"))
	} else {
		c.MasterKey = key
	}
	if js := get("JWT_SECRET"); len(js) < 32 {
		errs = append(errs, errors.New("JWT_SECRET is required and must be at least 32 characters"))
	} else {
		c.JWTSecret = []byte(js)
	}
	if c.Env == "production" && !c.CookieSecure {
		errs = append(errs, errors.New("COOKIE_SECURE must be true in production"))
	}
	return c, errors.Join(errs...)
}
