package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/fecristovao/nuvio-sync-bridge/internal/alert"
	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
)

func (a *app) telegram() *alert.Telegram {
	return alert.NewTelegram(a.cfg.TelegramURL, a.cfg.TelegramToken, a.cfg.TelegramChat, httpx.New("telegram", "nuvio-sync-bridge/"+version, 15*time.Second))
}

// notify is nil when no alert is configured.
func (a *app) notify() func(context.Context, string) error {
	switch {
	case a.cfg.TelegramToken != "" && a.cfg.TelegramChat != "":
		return a.telegram().Send
	case a.cfg.AlertURL != "":
		return alert.New(a.cfg.AlertURL, httpx.New("aviso", "nuvio-sync-bridge/"+version, 15*time.Second)).Send
	}
	return nil
}

func (a *app) alertTest(ctx context.Context) error {
	send := a.notify()
	if send == nil {
		return errors.New("avisos não configurados: defina TELEGRAM_BOT_TOKEN e TELEGRAM_CHAT_ID, ou ALERT_URL")
	}
	if err := send(ctx, "Teste do Nuvio Sync Bridge: os avisos estão funcionando."); err != nil {
		return err
	}
	fmt.Fprintln(a.out, "Aviso enviado. Confira se ele chegou.")
	return nil
}

func (a *app) telegramChat(ctx context.Context) error {
	if a.cfg.TelegramToken == "" {
		return errors.New("TELEGRAM_BOT_TOKEN não está configurado")
	}
	chats, err := a.telegram().Chats(ctx)
	if err != nil {
		return err
	}
	if len(chats) == 0 {
		return errors.New("ninguém escreveu para o bot nas últimas 24 h; mande uma mensagem para ele no Telegram e repita")
	}
	for _, c := range chats {
		fmt.Fprintf(a.out, "TELEGRAM_CHAT_ID=%d  %q\n", c.ID, c.Name())
	}
	return nil
}
