package crypto

import (
	"bytes"
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
)

func newCipher(t *testing.T) *Cipher {
	t.Helper()
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	c, err := New(key)
	require.NoError(t, err)
	return c
}

func TestRoundTrip(t *testing.T) {
	c := newCipher(t)
	for _, pt := range [][]byte{[]byte("secret credentials"), {}, bytes.Repeat([]byte("x"), 10000)} {
		blob, err := c.Encrypt(pt, []byte("device:1"))
		require.NoError(t, err)
		got, err := c.Decrypt(blob, []byte("device:1"))
		require.NoError(t, err)
		require.True(t, bytes.Equal(pt, got))
	}
}

func TestNonceIsUnique(t *testing.T) {
	c := newCipher(t)
	a, _ := c.Encrypt([]byte("same"), nil)
	b, _ := c.Encrypt([]byte("same"), nil)
	require.NotEqual(t, a, b)
}

func TestTamperAndWrongContext(t *testing.T) {
	c := newCipher(t)
	blob, _ := c.Encrypt([]byte("data"), []byte("ctx"))

	_, err := c.Decrypt(blob, []byte("other"))
	require.ErrorIs(t, err, ErrInvalidCiphertext)

	bad := append([]byte(nil), blob...)
	bad[len(bad)-1] ^= 0xff
	_, err = c.Decrypt(bad, []byte("ctx"))
	require.ErrorIs(t, err, ErrInvalidCiphertext)

	_, err = c.Decrypt([]byte("short"), nil)
	require.ErrorIs(t, err, ErrInvalidCiphertext)

	other := newCipher(t)
	_, err = other.Decrypt(blob, []byte("ctx"))
	require.ErrorIs(t, err, ErrInvalidCiphertext)
}

func TestKeySize(t *testing.T) {
	_, err := New(make([]byte, 16))
	require.Error(t, err)
}
