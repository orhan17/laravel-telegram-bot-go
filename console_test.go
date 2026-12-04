package telegrambot_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	telegrambot "github.com/orhan17/laravel-telegram-bot-go"
	"github.com/orhan17/laravel-telegram-bot-go/telegrambottest"
)

func TestSettingUpTheWebhook(t *testing.T) {
	client := newAppWith(t, env(map[string]string{
		"TELEGRAM_ALLOWED_UPDATES":         "message,callback_query",
		"TELEGRAM_WEBHOOK_MAX_CONNECTIONS": "10",
	}))
	bot := fake(t, client)
	secret := telegrambot.From(client.Context()).Default().WebhookSecret()

	client.Command("telegram:webhook --setup --drop-pending-updates").
		AssertSuccessful().
		AssertErrorOutputContains("Set the webhook of the main bot to https://bot.example.com/telegram/main/webhook.").
		AssertErrorOutputMissing(token)

	bot.AssertSentTimes("setWebhook", 1)
	bot.AssertSent("setWebhook", func(c telegrambottest.Call) bool {
		return c.Bot == "main" && c.String("url") == "https://bot.example.com/telegram/main/webhook" && c.String("secret_token") == secret &&
			c.String("allowed_updates") == `["message","callback_query"]` && c.String("max_connections") == "10" &&
			c.String("drop_pending_updates") == "true" && len(c.Files) == 0
	})
	bot.AssertNotSent("getWebhookInfo")
}

func TestAWebhookURLWithTheTokenIsNotPrinted(t *testing.T) {
	client := newAppWith(t, env(map[string]string{"TELEGRAM_WEBHOOK_URL": "https://bot.example.com/" + token + "/webhook"}))
	bot := fake(t, client)
	bot.Respond("getWebhookInfo", map[string]any{
		"url": "https://bot.example.com/" + token + "/webhook", "has_custom_certificate": false, "pending_update_count": 3,
		"last_error_date": 1767225600, "last_error_message": "Wrong response from the webhook: 500 Internal Server Error",
		"max_connections": 40, "ip_address": "203.0.113.7", "allowed_updates": []string{"message"},
	})

	client.Command("telegram:webhook --setup --info").
		AssertSuccessful().
		AssertErrorOutputContains("https://bot.example.com/<token>/webhook").
		AssertOutputContains("https://bot.example.com/<token>/webhook").
		AssertOutputContains("2026-01-01 00:00:00 UTC: Wrong response from the webhook: 500").
		AssertOutputContains("203.0.113.7").
		AssertOutputMissing(token).
		AssertErrorOutputMissing(token)

	bot.AssertSent("setWebhook", func(c telegrambottest.Call) bool { return strings.Contains(c.String("url"), token) })
	bot.AssertSent("setWebhook", func(c telegrambottest.Call) bool { return c.Params["drop_pending_updates"] == nil })
}

func TestTheWebhookNeedsHTTPS(t *testing.T) {
	client := newAppWith(t, env(map[string]string{"APP_URL": "http://localhost:8000"}))
	bot := fake(t, client)

	client.Command("telegram:webhook --setup").AssertFailed().AssertErrorOutputContains("telegram needs an HTTPS webhook URL")
	bot.AssertNothingSent()
}

func TestTheWebhookUploadsTheCertificate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "public.pem")
	if err := os.WriteFile(path, []byte("-----BEGIN CERTIFICATE-----"), 0o600); err != nil {
		t.Fatal(err)
	}
	client := newAppWith(t, env(map[string]string{"TELEGRAM_SUPPORT_CERTIFICATE_PATH": path}))
	bot := fake(t, client)

	client.Command("telegram:webhook support --setup").AssertSuccessful()

	bot.AssertSent("setWebhook", func(c telegrambottest.Call) bool {
		return c.Bot == "support" && len(c.Files) == 1 && c.Files[0].Field == "certificate" && c.Files[0].Name == "public.pem" &&
			c.String("url") == "https://bot.example.com/telegram/support/webhook"
	})
}

func TestRemovingAndShowingTheWebhook(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)

	client.Command("telegram:webhook --remove --drop-pending-updates").AssertSuccessful().
		AssertErrorOutputContains("Removed the webhook of the main bot.")
	client.Command("telegram:webhook --remove").AssertSuccessful()
	client.Command("telegram:webhook").AssertSuccessful().
		AssertOutputContains("The webhook of the main bot:").
		AssertOutputContains("none, the bot polls").
		AssertOutputContains("Telegram's default")

	calls := bot.Calls("deleteWebhook")
	if len(calls) != 2 || calls[0].String("drop_pending_updates") != "true" || calls[1].Params["drop_pending_updates"] != nil {
		t.Fatalf("calls = %+v", calls)
	}
	bot.AssertSentTimes("getWebhookInfo", 1)
}

func TestTheWebhookOfEveryBot(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)

	client.Command("telegram:webhook --all --setup").AssertSuccessful()

	calls := bot.Calls("setWebhook")
	if len(calls) != 2 || calls[0].Bot != "main" || calls[1].Bot != "support" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestTheWebhookCommandRefusesMixedOptions(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)

	client.Command("telegram:webhook support --all").AssertExitCode(2)
	client.Command("telegram:webhook --setup --remove").AssertExitCode(2)
	client.Command("telegram:webhook nobody").AssertFailed().AssertErrorOutputContains(`no bot is configured as "nobody": the bots are main, support`)
	bot.AssertNothingSent()
}

func TestAFailingWebhookCallFailsTheCommand(t *testing.T) {
	client := newApp(t)
	fake(t, client).Fail("setWebhook", http.StatusBadRequest, "Bad Request: bad webhook: Failed to resolve host")

	client.Command("telegram:webhook --setup").AssertFailed().
		AssertErrorOutputContains("Failed to resolve host").
		AssertErrorOutputMissing(token)
}

func pollUpdates(updates ...string) any {
	raw := make([]any, len(updates))
	for i, update := range updates {
		raw[i] = jsonValue(update)
	}

	return raw
}

func TestPollingHandlesTheWaitingUpdates(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)
	calls := 0
	bot.RespondWith("getUpdates", func(telegrambottest.Call) (any, error) {
		if calls++; calls == 1 {
			return pollUpdates(startUpdate, textUpdate), nil
		}
		return []any{}, nil
	})

	client.Command("telegram:poll --once -v").AssertSuccessful().
		AssertErrorOutputContains("Update 10000: message").
		AssertErrorOutputContains("Handled 2 updates.")

	bot.AssertReplied("Welcome, Test!")
	polls := bot.Calls("getUpdates")
	if len(polls) != 2 || polls[0].String("timeout") != "0" || polls[0].String("limit") != "100" || polls[0].Params["offset"] != nil ||
		polls[1].String("offset") != "10002" || polls[1].String("limit") != "1" {
		t.Fatalf("polls = %+v", polls)
	}
}

func TestPollingWithNothingWaitingConfirmsNothing(t *testing.T) {
	client := newAppWith(t, env(map[string]string{"TELEGRAM_SUPPORT_ALLOWED_UPDATES": "message"}))
	bot := fake(t, client)

	client.Command("telegram:poll support --once --limit 5").AssertSuccessful().AssertErrorOutputContains("Handled 0 updates.")

	polls := bot.Calls("getUpdates")
	if len(polls) != 1 || polls[0].Bot != "support" || polls[0].String("limit") != "5" || polls[0].String("allowed_updates") != `["message"]` {
		t.Fatalf("polls = %+v", polls)
	}
}

func TestPollingWhileAWebhookIsSetFails(t *testing.T) {
	client := newApp(t)
	fake(t, client).Fail("getUpdates", http.StatusConflict, "Conflict: can't use getUpdates method while webhook is active; use deleteWebhook to delete the webhook first")

	client.Command("telegram:poll").AssertFailed().AssertErrorOutputContains("run telegram:webhook --remove to poll instead")
	client.Command("telegram:poll --once").AssertFailed().AssertErrorOutputContains("run telegram:webhook --remove")
}

func TestPollingStopsOnAPermanentFailure(t *testing.T) {
	client := newApp(t)
	fake(t, client).Fail("getUpdates", http.StatusUnauthorized, "Unauthorized")

	client.Command("telegram:poll").AssertFailed().AssertErrorOutputContains("failed with 401: Unauthorized")
}

func TestPollingRefusesBadOptions(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)

	client.Command("telegram:poll --limit 0").AssertExitCode(2)
	client.Command("telegram:poll --limit 101").AssertExitCode(2)
	client.Command("telegram:poll --timeout -1").AssertExitCode(2)
	bot.AssertNothingSent()
}

func TestPollingTriesAgainAfterAPassingFailure(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)
	calls := 0
	bot.RespondWith("getUpdates", func(c telegrambottest.Call) (any, error) {
		switch calls++; calls {
		case 1:
			return nil, &telegrambot.Error{Code: http.StatusBadGateway, Description: "Bad Gateway"}
		case 2:
			return pollUpdates(startUpdate), nil
		}
		return nil, &telegrambot.Error{Code: http.StatusUnauthorized, Description: "Unauthorized"}
	})

	client.Command("telegram:poll --timeout 0").AssertFailed().
		AssertErrorOutputContains("Getting updates failed, trying again in 1s").
		AssertErrorOutputContains("401")

	bot.AssertReplied("Welcome, Test!")
	if polls := bot.Calls("getUpdates"); len(polls) != 3 || polls[2].String("offset") != "10001" || polls[1].Params["offset"] != nil {
		t.Fatalf("polls = %+v", polls)
	}
}

func TestRegisteringTheCommandsInTheMenu(t *testing.T) {
	secret := telegrambot.NewCommand("secret", "", noop).Hide()
	client := newApp(t, withCommands(start, greet, secret))
	bot := fake(t, client)

	client.Command("telegram:commands --scope all_private_chats --language en").AssertSuccessful().
		AssertOutputContains("/greet - Greet someone").
		AssertOutputMissing("/secret").
		AssertErrorOutputContains("Put 3 commands of the main bot in the menu.")
	client.Command("telegram:commands --all --delete").AssertSuccessful()
	client.Command("telegram:commands --scope everyone").AssertExitCode(2)

	bot.AssertSent("setMyCommands", func(c telegrambottest.Call) bool {
		return c.String("commands") == `[{"command":"start","description":"Start using the bot"},{"command":"greet","description":"Greet someone"},{"command":"help","description":"Get a list of available commands"}]` &&
			c.String("scope") == `{"type":"all_private_chats"}` && c.String("language_code") == "en"
	})
	deletes := bot.Calls("deleteMyCommands")
	if len(deletes) != 2 || deletes[0].Bot != "main" || deletes[1].Bot != "support" || deletes[0].Params["scope"] != nil {
		t.Fatalf("deletes = %+v", deletes)
	}
}

func TestAnEmptyMenuSendsAnEmptyList(t *testing.T) {
	client := newApp(t, func(cfg *telegrambot.Config) { cfg.WithoutHelp = true })
	bot := fake(t, client)

	client.Command("telegram:commands support").AssertSuccessful()

	bot.AssertSent("setMyCommands", func(c telegrambottest.Call) bool { return c.Bot == "support" && c.String("commands") == "[]" })
}
