// Package logging builds the JSON logger and scrubs credentials from it.
package logging

import (
	"io"
	"log/slog"
	"regexp"
	"strings"
)

const redacted = "[REDACTED]"

var (
	secretKey   = regexp.MustCompile(`(?i)(token|password|secret|authorization|apikey|api_key|publishable|email|device_code)`)
	secretValue = regexp.MustCompile(`simkl_[ar]t_[A-Za-z0-9_-]+|eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_.-]+|sb_(publishable|secret)_[A-Za-z0-9_-]+|(?i:bearer)\s+\S+`)
)

// New returns a JSON logger that redacts credentials by key and by shape.
func New(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if secretKey.MatchString(a.Key) {
				return slog.String(a.Key, redacted)
			}
			switch a.Value.Kind() {
			case slog.KindString:
				return slog.String(a.Key, Scrub(a.Value.String()))
			case slog.KindAny:
				if err, ok := a.Value.Any().(error); ok {
					return slog.String(a.Key, Scrub(err.Error()))
				}
			}
			return a
		},
	}))
}

// Scrub removes anything shaped like a credential from free text.
func Scrub(s string) string { return secretValue.ReplaceAllString(s, redacted) }

// ParseLevel accepts debug, info, warn and error.
func ParseLevel(s string) (slog.Level, error) {
	var l slog.Level
	err := l.UnmarshalText([]byte(strings.ToUpper(s)))
	return l, err
}
