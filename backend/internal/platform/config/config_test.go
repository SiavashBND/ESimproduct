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
