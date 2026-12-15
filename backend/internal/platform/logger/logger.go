// Package logger builds the structured JSON logger used across the service.
package logger

import (
	"io"
	"log/slog"
	"strings"
)

// New returns a JSON slog logger. Sensitive attribute keys are redacted.
func New(w io.Writer, level string) *slog.Logger {
	var lv slog.Level
	if err := lv.UnmarshalText([]byte(strings.ToUpper(level))); err != nil {
		lv = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: lv,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if isSensitive(a.Key) {
				return slog.String(a.Key, "[REDACTED]")
			}
			return a
		},
	}))
}

func isSensitive(key string) bool {
	k := strings.ToLower(key)
	for _, s := range []string{"password", "secret", "token", "authorization", "api_key", "apikey", "cookie", "credential"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}
