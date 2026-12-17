package native

import (
	"capivaraflow/internal/netguard"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// TelegramAPI is where the Bot API answers (tests point it elsewhere).
var TelegramAPI = "https://api.telegram.org"

// TelegramUpdates asks the bot's pending updates from offset on, waiting up
// to wait for one to arrive (long polling). offset -1 gives only the newest.
func TelegramUpdates(ctx context.Context, token string, offset int64, wait time.Duration) ([]map[string]any, error) {
	if token == "" {
		return nil, errors.New("the Telegram connection has no token")
	}
	q := url.Values{"timeout": {strconv.Itoa(int(wait.Seconds()))}, "allowed_updates": {`["message"]`}}
	if offset != 0 {
		q.Set("offset", strconv.FormatInt(offset, 10))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, TelegramAPI+"/bot"+token+"/getUpdates?"+q.Encode(), nil)
	if err != nil {
		return nil, errors.New("could not reach Telegram")
	}
	res, err := netguard.Client(wait + 15*time.Second).Do(req)
	if err != nil {
		return nil, errors.New("could not reach Telegram") // the address holds the token: never echo it
	}
	defer res.Body.Close()
	var out struct {
		OK          bool             `json:"ok"`
		Description string           `json:"description"`
		Result      []map[string]any `json:"result"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("Telegram answered %d", res.StatusCode)
	}
	if !out.OK {
		if res.StatusCode == http.StatusConflict {
			return nil, errors.New("Telegram refused: this bot already delivers its messages somewhere else (a webhook, or another program reading them). A bot's messages can be read from one place only")
		}
		return nil, fmt.Errorf("Telegram refused: %s", out.Description)
	}
	return out.Result, nil
}

// TelegramUpdateID reads an update's number.
func TelegramUpdateID(u map[string]any) int64 {
	f, _ := u["update_id"].(float64)
	return int64(f)
}

// TelegramMessage shapes an update's message for a workflow: the fields a
// reply needs on top, the whole message under "message". False for updates
// that are not a message.
func TelegramMessage(u map[string]any) (domain.Item, bool) {
	m, ok := u["message"].(map[string]any)
	if !ok {
		return nil, false
	}
	chat, _ := m["chat"].(map[string]any)
	from, _ := m["from"].(map[string]any)
	id := func(v any) string {
		if f, ok := v.(float64); ok {
			return strconv.FormatInt(int64(f), 10)
		}
		return ""
	}
	text, _ := m["text"].(string)
	if text == "" {
		text, _ = m["caption"].(string)
	}
	name, _ := from["first_name"].(string)
	if last, _ := from["last_name"].(string); last != "" {
		name += " " + last
	}
	return domain.Item{"chatId": id(chat["id"]), "text": text, "messageId": id(m["message_id"]),
		"fromId": id(from["id"]), "fromName": name, "username": from["username"], "chatType": chat["type"],
		"date": m["date"], "message": m}, true
}

func telegramTrigger() nodes.Node {
	return define(nodes.Descriptor{
		Type: "trigger.telegram", DisplayName: "When a Telegram message arrives", Product: "Telegram", Brand: "telegram", Category: "trigger", Icon: "send", Kind: nodes.KindTrigger,
		Description: "Starts the workflow each time someone writes to your Telegram bot.",
		Credentials: []string{"telegramApi"},
		Params: []nodes.ParamSpec{
			{Name: "chatId", Label: "Only from this chat", Type: nodes.TString, NoExpr: true, Placeholder: "any chat",
				Description: "A chat ID; empty accepts every chat that writes to the bot."},
		},
		AgentHints: `Needs a credential of type telegramApi (the bot's token). The published + active workflow reads the bot's new messages within seconds; one run per message. ` +
			`Output, one item: {chatId, text, messageId, fromId, fromName, username, chatType, date, message (the whole Telegram message)}. ` +
			`Answer with telegram.sendMessage and chatId {{ $json.chatId }}. To remember earlier messages keep them in a table (table.insert with chatId, role, text) and read them back with table.query filtered by chatId. ` +
			`A bot's messages can be read from one place only: one active workflow per bot. A test run takes a message that is waiting (write to the bot first) or the trigger's pinData. Example: {}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		if in := c.Input(); len(in) == 1 && in[0]["chatId"] != nil {
			return nodes.Main(in), nil
		}
		_, cred, err := c.Credential()
		if err != nil || cred == nil {
			return nil, errors.New("select a Telegram connection for this step")
		}
		ups, err := TelegramUpdates(c.Ctx(), credString(cred, "token"), 0, 0)
		if err != nil {
			return nil, err
		}
		only, _ := c.Raw("chatId").(string)
		for i := len(ups) - 1; i >= 0; i-- {
			if item, ok := TelegramMessage(ups[i]); ok && (only == "" || item["chatId"] == only) {
				c.Log("test run: the newest message waiting (it stays waiting for the active workflow)")
				return nodes.Main([]domain.Item{item}), nil
			}
		}
		return nil, errors.New("no message is waiting: write something to the bot and test again (an active workflow with this bot takes the messages as they arrive)")
	})
}
