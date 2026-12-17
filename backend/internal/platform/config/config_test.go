package config

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func valid() map[string]string {
	return map[string]string{
		"DATABASE_URL": "postgres://x", "JWT_SECRET": strings.Repeat("a", 32),
		"MASTER_KEY": base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
}

func TestLoadDefaults(t *testing.T) {
	c, err := load(env(valid()))
	require.NoError(t, err)
	require.Equal(t, 15*time.Minute, c.AccessTTL)
	require.Equal(t, ":8080", c.HTTPAddr)
	require.False(t, c.CookieSecure)
	require.Len(t, c.MasterKey, 32)
}

func TestLoadErrors(t *testing.T) {
	_, err := load(env(map[string]string{}))
	require.ErrorContains(t, err, "DATABASE_URL")
	require.ErrorContains(t, err, "MASTER_KEY")
	require.ErrorContains(t, err, "JWT_SECRET")

	m := valid()
	m["MASTER_KEY"] = base64.StdEncoding.EncodeToString(make([]byte, 16))
	_, err = load(env(m))
	require.ErrorContains(t, err, "32 bytes")

	m = valid()
	m["ACCESS_TOKEN_TTL"], m["RATE_LIMIT_PER_MIN"], m["TRUST_PROXY"] = "x", "-1", "maybe"
	_, err = load(env(m))
	require.ErrorContains(t, err, "ACCESS_TOKEN_TTL")
	require.ErrorContains(t, err, "RATE_LIMIT_PER_MIN")
	require.ErrorContains(t, err, "TRUST_PROXY")
}

func TestProductionRequiresSecureCookie(t *testing.T) {
	m := valid()
	m["APP_ENV"] = "production"
	c, err := load(env(m))
	require.NoError(t, err)
	require.True(t, c.CookieSecure)

	m["COOKIE_SECURE"] = "false"
	_, err = load(env(m))
	require.ErrorContains(t, err, "COOKIE_SECURE")
}

func TestCORSOrigins(t *testing.T) {
	m := valid()
	m["CORS_ORIGINS"] = " http://a.test , ,http://b.test"
	c, err := load(env(m))
	require.NoError(t, err)
	require.Equal(t, []string{"http://a.test", "http://b.test"}, c.CORSOrigins)
}

func TestDeviceSettings(t *testing.T) {
	c, err := load(env(valid()))
	require.NoError(t, err)
	require.Equal(t, time.Minute, c.DevicePollInterval)
	require.Equal(t, 3, c.DeviceOfflineAfter)
	require.True(t, c.EnableMockAdapter, "mock adapter is on outside production")

	m := valid()
	m["DEVICE_POLL_INTERVAL"], m["DEVICE_OFFLINE_THRESHOLD"], m["APP_ENV"], m["COOKIE_SECURE"] = "0", "5", "production", "true"
	c, err = load(env(m))
	require.NoError(t, err)
	require.Zero(t, c.DevicePollInterval, "0 disables the poller")
	require.Equal(t, 5, c.DeviceOfflineAfter)
	require.False(t, c.EnableMockAdapter, "mock adapter is off in production")

	m["DEVICE_POLL_INTERVAL"] = "soon"
	_, err = load(env(m))
	require.ErrorContains(t, err, "DEVICE_POLL_INTERVAL")
}

func TestLineAndESimSettings(t *testing.T) {
	c, err := load(env(valid()))
	require.NoError(t, err)
	require.Equal(t, 15*time.Minute, c.ESimSyncInterval)
	require.Equal(t, 7, c.LineExpiryWarnDays)

	m := valid()
	m["ESIM_SYNC_INTERVAL"], m["LINE_EXPIRY_WARN_DAYS"] = "0", "30"
	c, err = load(env(m))
	require.NoError(t, err)
	require.Zero(t, c.ESimSyncInterval)
	require.Equal(t, 30, c.LineExpiryWarnDays)

	m["ESIM_SYNC_INTERVAL"], m["LINE_EXPIRY_WARN_DAYS"] = "later", "0"
	_, err = load(env(m))
	require.ErrorContains(t, err, "ESIM_SYNC_INTERVAL")
	require.ErrorContains(t, err, "LINE_EXPIRY_WARN_DAYS")
}

func TestEmailSettings(t *testing.T) {
	c, err := load(env(valid()))
	require.NoError(t, err)
	require.Equal(t, 15*time.Minute, c.EmailSyncInterval)
	require.Empty(t, c.EmailProvider)

	m := valid()
	m["EMAIL_SYNC_INTERVAL"], m["EMAIL_PROVIDER"], m["WORKSPACE_DOMAIN"] = "0", " mock ", " Corp.Example "
	c, err = load(env(m))
	require.NoError(t, err)
	require.Zero(t, c.EmailSyncInterval)
	require.Equal(t, "mock", c.EmailProvider)
	require.Equal(t, "corp.example", c.WorkspaceDomain)

	m["EMAIL_SYNC_INTERVAL"] = "soon"
	_, err = load(env(m))
	require.ErrorContains(t, err, "EMAIL_SYNC_INTERVAL")
}
