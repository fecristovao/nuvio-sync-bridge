package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/fecristovao/nuvio-sync-bridge/internal/httpx"
	"github.com/fecristovao/nuvio-sync-bridge/internal/logging"
)

const telegramLimit = 4096 // characters

// Telegram talks to one bot. The token is part of every address, so addresses
// never reach logs or errors.
type Telegram struct {
	base string
	chat string
	http *httpx.Client
}

// NewTelegram uses the Bot API at server, usually https://api.telegram.org.
func NewTelegram(server, token, chat string, h *httpx.Client) *Telegram {
	return &Telegram{base: server + "/bot" + token, chat: chat, http: h}
}

// call runs a Bot API method. Every answer is JSON with ok and result.
func (t *Telegram) call(ctx context.Context, op, method string, params, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	resp, err := t.http.Do(ctx, httpx.Request{Op: op, Method: http.MethodPost, URL: t.base + "/" + method, ContentType: "application/json", Body: body})
	if err != nil {
		return err
	}
	var out struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	if err := t.http.Decode(op, resp.Body, &out); err != nil {
		return err
	}
	if !out.OK {
		return t.http.ContractError(op, "o Telegram não confirmou")
	}
	if result == nil {
		return nil
	}
	return t.http.Decode(op, out.Result, result)
}

// Send delivers one message, as plain text.
func (t *Telegram) Send(ctx context.Context, text string) error {
	text = logging.Scrub(text)
	if runes := []rune(text); len(runes) > telegramLimit {
		text = string(runes[:telegramLimit])
	}
	return t.call(ctx, "envio", "sendMessage", map[string]any{"chat_id": t.chat, "text": text}, nil)
}

// Chat is a conversation that recently wrote to the bot.
type Chat struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	FirstName string `json:"first_name"`
}

// Name is how the conversation appears to a person.
func (c Chat) Name() string {
	if c.Title != "" {
		return c.Title
	}
	return c.FirstName
}

// Chats lists who wrote to the bot lately. Nothing is confirmed to Telegram, so
// asking again shows the same conversations.
func (t *Telegram) Chats(ctx context.Context) ([]Chat, error) {
	var updates []struct {
		Message *struct {
			Chat Chat `json:"chat"`
		} `json:"message"`
	}
	if err := t.call(ctx, "conversas", "getUpdates", map[string]any{"allowed_updates": []string{"message"}}, &updates); err != nil {
		return nil, err
	}
	var chats []Chat
	for _, u := range updates {
		if u.Message != nil && !slices.ContainsFunc(chats, func(c Chat) bool { return c.ID == u.Message.Chat.ID }) {
			chats = append(chats, u.Message.Chat)
		}
	}
	return chats, nil
}
