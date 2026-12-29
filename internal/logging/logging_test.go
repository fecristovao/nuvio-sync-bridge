package logging

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestRedaction(t *testing.T) {
	var b bytes.Buffer
	l := New(&b, slog.LevelInfo)
	jwt := "eyJhbGciOiJub25l.eyJzdWIiOiJ4In0.assinatura"
	l.Info("x", "access_token", "valor-a", "email", "pessoa@example.com",
		slog.Group("g", "password", "valor-b"),
		"error", errors.New("falhou com simkl_at_abc123 e "+jwt), "nota", "Bearer valor-c")
	for _, leak := range []string{"valor-a", "pessoa@", "valor-b", "abc123", "eyJ", "valor-c"} {
		if strings.Contains(b.String(), leak) {
			t.Errorf("vazou %q em %s", leak, b.String())
		}
	}
}
