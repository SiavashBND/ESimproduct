package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

var fastParams = HashParams{MemoryKiB: 8, Time: 1, Threads: 1}

func TestPasswordHash(t *testing.T) {
	h := NewHasher(fastParams)
	enc, err := h.Hash("correct horse battery")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(enc, "$argon2id$v=19$m=8,t=1,p=1$"))

	ok, err := h.Verify("correct horse battery", enc)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = h.Verify("wrong", enc)
	require.NoError(t, err)
	require.False(t, ok)

	enc2, _ := h.Hash("correct horse battery")
	require.NotEqual(t, enc, enc2, "salt must be random")

	for _, bad := range []string{"", "plain", "$bcrypt$x$y$z$w", "$argon2id$v=1$m=8,t=1,p=1$AAAA$AAAA", "$argon2id$v=19$bad$AAAA$AAAA", "$argon2id$v=19$m=8,t=1,p=1$!!$AAAA"} {
		_, err := h.Verify("x", bad)
		require.Error(t, err, bad)
	}
}

func TestAccessToken(t *testing.T) {
	secret := []byte(strings.Repeat("s", 32))
	uid, sid := uuid.New(), uuid.New()
	now := time.Now()

	tok, err := signAccessToken(secret, uid, sid, time.Minute, now)
	require.NoError(t, err)
	gu, gs, err := parseAccessToken(secret, tok)
	require.NoError(t, err)
	require.Equal(t, uid, gu)
	require.Equal(t, sid, gs)

	_, _, err = parseAccessToken([]byte(strings.Repeat("x", 32)), tok)
	require.Error(t, err, "wrong secret")

	expired, _ := signAccessToken(secret, uid, sid, time.Minute, now.Add(-time.Hour))
	_, _, err = parseAccessToken(secret, expired)
	require.Error(t, err, "expired")

	_, _, err = parseAccessToken(secret, "not.a.jwt")
	require.Error(t, err)
	_, _, err = parseAccessToken(secret, tok[:len(tok)-2]+"xx")
	require.Error(t, err, "tampered")
}

func TestAPIKey(t *testing.T) {
	k, prefix, hash, err := NewAPIKey()
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(k, "esk_"))
	require.Equal(t, k[:8], prefix)
	require.Equal(t, HashToken(k), hash)
	require.Len(t, hash, 64)
	k2, _, _, _ := NewAPIKey()
	require.NotEqual(t, k, k2)
}

func TestPrincipal(t *testing.T) {
	id := uuid.New()
	p := NewPrincipal(id, "users:read")
	require.True(t, p.Can("users:read"))
	require.False(t, p.Can("users:write"))
	require.Equal(t, id, p.ID())
	require.Equal(t, []string{"users:read"}, p.Permissions())
	got, ok := PrincipalFrom(WithPrincipal(t.Context(), p))
	require.True(t, ok)
	require.Equal(t, p, got)
	_, ok = PrincipalFrom(t.Context())
	require.False(t, ok)
}
