// Package health lets the healthcheck command see whether the worker loop is
// alive. It measures the loop, not the external services: restarting the
// container would not fix those.
package health

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const fileName = "heartbeat"

// Beat records that the loop promises to beat again before deadline.
func Beat(dir string, deadline time.Time) error {
	tmp := filepath.Join(dir, fileName+".tmp")
	if err := os.WriteFile(tmp, []byte(deadline.UTC().Format(time.RFC3339)), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, fileName))
}

// Check fails when the loop missed its own deadline or never started.
func Check(dir string, now time.Time) error {
	raw, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		return errors.New("worker sem heartbeat")
	}
	deadline, err := time.Parse(time.RFC3339, strings.TrimSpace(string(raw)))
	if err != nil {
		return errors.New("heartbeat ilegível")
	}
	if now.After(deadline) {
		return fmt.Errorf("worker parado: prazo venceu em %s", deadline.Format(time.RFC3339))
	}
	return nil
}
