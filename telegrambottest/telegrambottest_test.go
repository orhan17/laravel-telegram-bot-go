package telegrambottest_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	telegrambot "github.com/orhan17/laravel-telegram-bot-go"
	"github.com/orhan17/laravel-telegram-bot-go/telegrambottest"
)

func newApp(t *testing.T) *laraveltest.Client {
	t.Helper()

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{telegrambot.New(func(cfg *telegrambot.Config) {
			cfg.Commands = []telegrambot.Command{
				telegrambot.NewCommand("start", "Start", func(c *telegrambot.Context) error {
					_, err := c.Reply("Welcome!")
					return err
				}),
			}
			cfg.Handlers = []telegrambot.Handler{telegrambot.OnCallbackQuery(func(c *telegrambot.Context) error {
				return c.AnswerCallbackQuery(telegrambot.Params{"text": "Got " + c.Update.CallbackQuery.Data})
			})}
		})},
	}, laraveltest.Env(map[string]string{
		"APP_URL":               "https://bot.example.com",
		"TELEGRAM_BOT_TOKEN":    "123:secret_token",
		"TELEGRAM_BOT_USERNAME": "AcmeBot",
	}))
}

// recorder is a testing.TB that records failures instead of failing.
type recorder struct {
	testing.TB
	failures []string
}

func (r *recorder) Helper() {}
func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, format)
}

func TestPostUpdateRunsTheCommands(t *testing.T) {
	client := newApp(t)
	bot := telegrambottest.New(t, client)

	telegrambottest.PostUpdate(client, "", telegrambottest.TextUpdate(42, "👋 /start@AcmeBot now")).AssertOK()
	telegrambottest.PostUpdate(client, "main", telegrambottest.CallbackUpdate(42, "yes")).AssertOK()

	bot.AssertReplied("Welcome!")
	bot.AssertSent("sendMessage", func(c telegrambottest.Call) bool { return c.Bot == "main" && c.String("chat_id") == "42" })
	bot.AssertSent("answerCallbackQuery", func(c telegrambottest.Call) bool { return c.String("text") == "Got yes" })
	bot.AssertSentTimes("sendMessage", 1)
	bot.AssertNotSent("sendPhoto")
	client.AssertNothingReported()
}

func TestTextUpdateMarksEveryCommand(t *testing.T) {
	update := telegrambottest.TextUpdate(1, "/a x /bb 🙂 /c")
	entities := update.Message.Entities
	if len(entities) != 3 || entities[0].Offset != 0 || entities[0].Length != 2 || entities[1].Offset != 5 || entities[1].Length != 3 ||
		entities[2].Offset != 12 || entities[2].Length != 2 {
		t.Fatalf("entities = %+v", entities)
	}
	if got := update.Message.EntityText(entities[2]); got != "/c" {
		t.Fatalf("the last command is %q", got)
	}
	if plain := telegrambottest.TextUpdate(1, "no commands / here"); len(plain.Message.Entities) != 0 {
		t.Fatalf("entities = %+v", plain.Message.Entities)
	}
	if a, b := telegrambottest.TextUpdate(1, "x"), telegrambottest.TextUpdate(1, "x"); a.UpdateID == b.UpdateID {
		t.Fatal("two updates share an ID")
	}
}

func TestTheFakeAnswersWithPlausibleResults(t *testing.T) {
	client := newApp(t)
	bot := telegrambottest.New(t, client)
	ctx := client.Context()
	main := telegrambot.From(ctx).Default()

	me, err := main.GetMe(ctx)
	if err != nil || me.Username != "AcmeBot" || me.FirstName != "main" || !me.IsBot {
		t.Fatalf("me = %+v, err = %v", me, err)
	}
	sent, err := main.SendMessage(ctx, telegrambot.Params{"chat_id": "@acme_news", "text": "Hi"})
	if err != nil || sent.Chat.Username != "acme_news" || sent.Chat.Type != "channel" || sent.Text != "Hi" || sent.MessageID == 0 {
		t.Fatalf("sent = %+v, err = %v", sent, err)
	}
	again, _ := main.SendMessage(ctx, telegrambot.Params{"chat_id": "77", "text": "Hi"})
	if again.MessageID == sent.MessageID || again.Chat.ID != 77 {
		t.Fatalf("again = %+v", again)
	}
	group, err := main.SendMediaGroup(ctx, telegrambot.Params{"chat_id": 1, "media": []telegrambot.Params{{"type": "photo", "media": telegrambot.FileID("a")}, {"type": "photo", "media": telegrambot.FileID("b")}}})
	if err != nil || len(group) != 2 {
		t.Fatalf("group = %+v, err = %v", group, err)
	}
	copied, err := main.CopyMessage(ctx, telegrambot.Params{"chat_id": 1, "from_chat_id": 2, "message_id": 3})
	if err != nil || copied.MessageID == 0 {
		t.Fatalf("copied = %+v, err = %v", copied, err)
	}
	chat, err := main.GetChat(ctx, 5)
	if err != nil || chat.ID != 5 || chat.Type != "private" {
		t.Fatalf("chat = %+v, err = %v", chat, err)
	}
	info, err := main.GetWebhookInfo(ctx)
	if err != nil || info.URL != "" {
		t.Fatalf("info = %+v, err = %v", info, err)
	}
	updates, err := main.GetUpdates(ctx, nil)
	if err != nil || len(updates) != 0 {
		t.Fatalf("updates = %+v, err = %v", updates, err)
	}
	for _, method := range []string{"sendChatAction", "setChatTitle", "editMessageText"} {
		ok, err := main.Call[bool](ctx, method, telegrambot.Params{"inline_message_id": "x"})
		if err != nil || !ok {
			t.Fatalf("%s = %v, %v", method, ok, err)
		}
	}
	forwarded, err := main.ForwardMessage(ctx, telegrambot.Params{"chat_id": 3})
	if err != nil || forwarded.Chat.ID != 3 {
		t.Fatalf("forwarded = %+v, err = %v", forwarded, err)
	}

	if calls := bot.Calls(""); len(calls) != 12 {
		t.Fatalf("%d calls", len(calls))
	}
	if calls := bot.Calls("sendMessage"); len(calls) != 2 || calls[0].String("chat_id") != "@acme_news" || calls[1].String("missing") != "" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestRespondAndFail(t *testing.T) {
	client := newApp(t)
	bot := telegrambottest.New(t, client).
		Respond("getMe", map[string]any{"id": 9, "is_bot": true, "first_name": "Other"}).
		Fail("sendMessage", http.StatusForbidden, "Forbidden: bot was blocked by the user").
		RespondWith("sendDice", func(telegrambottest.Call) (any, error) { return nil, errors.New("server exploded") })
	ctx := client.Context()
	main := telegrambot.From(ctx).Default()

	if me, _ := main.GetMe(ctx); me.ID != 9 {
		t.Fatalf("me = %+v", me)
	}
	_, err := main.SendMessage(ctx, telegrambot.Params{"chat_id": 1, "text": "x"})
	if failure, ok := errors.AsType[*telegrambot.Error](err); !ok || !failure.Blocked() || !strings.Contains(failure.Description, "blocked") {
		t.Fatalf("err = %v", err)
	}
	_, err = main.SendDice(ctx, telegrambot.Params{"chat_id": 1})
	if failure, ok := errors.AsType[*telegrambot.Error](err); !ok || failure.Code != 500 || failure.Description != "server exploded" {
		t.Fatalf("err = %v", err)
	}
	bot.AssertSentTimes("sendMessage", 1)
}

func TestFailedAssertionsReportTheCalls(t *testing.T) {
	client := newApp(t)
	r := &recorder{TB: t}
	bot := telegrambottest.New(r, client)

	bot.AssertNothingSent()
	bot.AssertSent("sendMessage")
	if len(r.failures) != 1 {
		t.Fatalf("failures = %q", r.failures)
	}

	telegrambot.From(client.Context()).Default().SendMessage(client.Context(), telegrambot.Params{"chat_id": 1, "text": "x"})
	bot.AssertSent("sendMessage")
	bot.AssertSent("sendMessage", func(c telegrambottest.Call) bool { return c.String("text") == "x" })
	bot.AssertNotSent("sendPhoto")
	bot.AssertNotSent("sendMessage", func(c telegrambottest.Call) bool { return c.String("text") == "y" })
	bot.AssertSentTimes("sendMessage", 1)
	bot.AssertReplied("x")
	if len(r.failures) != 1 {
		t.Fatalf("failures = %q", r.failures)
	}

	bot.AssertNothingSent()
	bot.AssertSent("sendMessage", func(c telegrambottest.Call) bool { return false })
	bot.AssertSent("sendMessage", func(telegrambottest.Call) bool { return true }, func(telegrambottest.Call) bool { return false })
	bot.AssertNotSent("sendMessage")
	bot.AssertSentTimes("sendMessage", 2)
	bot.AssertReplied("y")
	if len(r.failures) != 7 {
		t.Fatalf("failures = %q", r.failures)
	}
}

func TestCallStringFormatsEveryKindOfValue(t *testing.T) {
	call := telegrambottest.Call{Params: map[string]any{"n": float64(-1001234567890), "f": 1.5, "s": "x", "b": true, "m": map[string]any{"b": 1, "a": 2}}}
	for key, want := range map[string]string{"n": "-1001234567890", "f": "1.5", "s": "x", "b": "true", "m": `{"a":2,"b":1}`, "none": ""} {
		if got := call.String(key); got != want {
			t.Errorf("String(%q) = %q, want %q", key, got, want)
		}
	}
}
