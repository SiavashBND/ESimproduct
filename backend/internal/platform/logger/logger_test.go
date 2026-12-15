package logger

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestJSONAndRedaction(t *testing.T) {
	var buf bytes.Buffer
	New(&buf, "debug").Info("login", "email", "a@b.c", "password", "hunter2", "refresh_token", "tok", "Authorization", "Bearer x")
	var m map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &m))
	require.Equal(t, "login", m["msg"])
	require.Equal(t, "a@b.c", m["email"])
	for _, k := range []string{"password", "refresh_token", "Authorization"} {
		require.Equal(t, "[REDACTED]", m[k], k)
	}
	require.NotContains(t, buf.String(), "hunter2")
}

func TestLevel(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, "error")
	l.Info("hidden")
	require.Empty(t, buf.String())
	New(&buf, "bogus").Info("shown") // falls back to info
	require.Contains(t, buf.String(), "shown")
}
