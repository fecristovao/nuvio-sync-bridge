package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/alert"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
	"github.com/fecristovao/nuvio-sync-bridge/internal/store"
)

// backup streams a consistent copy of the database to the output while the
// worker keeps running. The copy holds credentials, like the original.
func (a *app) backup(ctx context.Context) error {
	if f, ok := a.out.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			return errors.New("redirecione a saída para um arquivo: backup > arquivo.db (sem -t no docker)")
		}
	}
	if _, err := os.Stat(filepath.Join(a.cfg.DataDir, "bridge.db")); err != nil {
		return errors.New("não há banco para copiar em DATA_DIR")
	}
	// A copy interrupted by a crash would hold the space forever.
	old, err := filepath.Glob(filepath.Join(a.cfg.DataDir, "backup-*.tmp"))
	if err != nil {
		return err
	}
	for _, name := range old {
		if info, err := os.Stat(name); err == nil && time.Since(info.ModTime()) > time.Hour {
			_ = os.Remove(name) // only wastes space if it stays
		}
	}
	st, err := store.Open(ctx, a.cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	path := filepath.Join(a.cfg.DataDir, "backup-"+a.owner+".tmp")
	defer os.Remove(path)
	if err := st.Backup(ctx, path); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(a.out, f); err != nil {
		return fmt.Errorf("cópia incompleta; descarte o arquivo: %w", err)
	}
	return nil
}

func (a *app) alerts() *alert.Sender {
	return alert.New(a.cfg.AlertURL, httpx.New("aviso", "nuvio-sync-bridge/"+version, 15*time.Second))
}

func (a *app) alertTest(ctx context.Context) error {
	if a.cfg.AlertURL == "" {
		return errors.New("ALERT_URL não está configurada")
	}
	if err := a.alerts().Send(ctx, "Teste do Nuvio Sync Bridge: os avisos estão funcionando."); err != nil {
		return err
	}
	fmt.Fprintln(a.out, "Aviso enviado. Confira se ele chegou.")
	return nil
}
