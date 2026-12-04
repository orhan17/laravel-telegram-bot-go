package telegrambot_test

import (
	"crypto/sha256"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	telegrambot "github.com/orhan17/laravel-telegram-bot-go"
	"github.com/orhan17/laravel-telegram-bot-go/telegrambottest"
)

var start = telegrambot.NewCommand("start", "Start using the bot", func(c *telegrambot.Context) error {
	_, err := c.Reply("Welcome, " + c.From().FirstName + "!")
	return err
})

func TestTheWebhookRunsACommand(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)

	post(client, "main", startUpdate).AssertOK()

	bot.AssertSentTimes("sendMessage", 1)
	bot.AssertSent("sendMessage", func(c telegrambottest.Call) bool {
		return c.Bot == "main" && c.String("chat_id") == "1111111" && c.String("text") == "Welcome, Test!"
	})
	client.AssertNothingReported()
}

func TestTheWebhookRefusesRequestsWithoutTheSecret(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)
	secret := telegrambot.From(client.Context()).Bot("main").WebhookSecret()

	for name, header := range map[string]string{
		"missing":       "",
		"wrong":         "not-the-secret",
		"prefix":        secret[:len(secret)-1],
		"longer":        secret + "a",
		"other case":    strings.ToUpper(secret),
		"support's":     telegrambot.From(client.Context()).Bot("support").WebhookSecret(),
		"bot token":     token,
		"empty-looking": " ",
	} {
		t.Run(name, func(t *testing.T) {
			request := client.Client
			if header != "" {
				request = client.WithHeader(telegrambot.SecretHeader, header).Client
			}
			request.PostBody("/telegram/main/webhook", "application/json", []byte(startUpdate)).AssertStatus(http.StatusForbidden)
		})
	}

	bot.AssertNothingSent()
}

// The check compares digests of the header and the secret. A header whose
// digest starts as the secret's does is still refused.
func TestASecretWithASimilarDigestIsRefused(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)
	want := sha256.Sum256([]byte(telegrambot.From(client.Context()).Bot("main").WebhookSecret()))

	header := ""
	for i := 0; header == ""; i++ {
		candidate := "guess-" + strconv.Itoa(i)
		if got := sha256.Sum256([]byte(candidate)); got[0] == want[0] && got[1] == want[1] {
			header = candidate
		}
	}
	client.WithHeader(telegrambot.SecretHeader, header).
		PostBody("/telegram/main/webhook", "application/json", []byte(startUpdate)).
		AssertForbidden()

	bot.AssertNothingSent()
}

func TestTheWebhookOfAnUnknownBotIsNotFound(t *testing.T) {
	client := newApp(t)

	client.WithHeader(telegrambot.SecretHeader, "x").
		PostBody("/telegram/nobody/webhook", "application/json", []byte(startUpdate)).
		AssertNotFound()
}

func TestAConfiguredSecretReplacesTheDerivedOne(t *testing.T) {
	client := newAppWith(t, env(map[string]string{"TELEGRAM_WEBHOOK_SECRET": "my_Secret-1"}), withCommands(start))
	bot := fake(t, client)

	if got := telegrambot.From(client.Context()).Bot("main").WebhookSecret(); got != "my_Secret-1" {
		t.Fatalf("the secret is %q", got)
	}
	client.WithHeader(telegrambot.SecretHeader, "my_Secret-1").
		PostBody("/telegram/main/webhook", "application/json", []byte(startUpdate)).AssertOK()
	bot.AssertSentTimes("sendMessage", 1)
}

func TestTheDerivedSecretDependsOnTheToken(t *testing.T) {
	client := newApp(t)
	tg := telegrambot.From(client.Context())

	main, support := tg.Bot("main").WebhookSecret(), tg.Bot("support").WebhookSecret()
	if main == support || len(main) != 64 || strings.Contains(main, "AAH") {
		t.Fatalf("the derived secrets are %q and %q", main, support)
	}
	if again := telegrambot.From(newApp(t).Context()).Bot("main").WebhookSecret(); again != main {
		t.Fatalf("the derived secret changed from %q to %q", main, again)
	}
}

var errBroken = errors.New("the database is down")

func TestAFailingHandlerIsReportedAndTelegramGetsOK(t *testing.T) {
	var ran []string
	client := newApp(t,
		withCommands(telegrambot.NewCommand("start", "Start", func(*telegrambot.Context) error {
			ran = append(ran, "start")
			return errBroken
		})),
		withHandlers(
			telegrambot.OnAny(func(*telegrambot.Context) error {
				ran = append(ran, "panics")
				panic("boom")
			}),
			telegrambot.OnAny(func(*telegrambot.Context) error {
				ran = append(ran, "after")
				return nil
			}),
		),
	)
	fake(t, client)

	post(client, "main", startUpdate).AssertOK()

	if strings.Join(ran, ",") != "start,panics,after" {
		t.Fatalf("ran %v", ran)
	}
	client.AssertReported(errBroken)
	post(client, "main", textUpdate).
		AssertOK().
		AssertReportedWhere(func(err *telegrambot.HandlerError) bool {
			return err.Panic == "boom" && err.Handler == "the * handler" && err.UpdateID == 10001 && err.Bot == "main" &&
				strings.Contains(err.Error(), "panicked on update 10001: boom")
		})
}

func TestAnUpdateThatDoesNotDecodeIsReported(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)
	secret := telegrambot.From(client.Context()).Bot("main").WebhookSecret()

	for _, body := range []string{"", "  ", "not json", `{"update_id":"x"}`, "[1,2]"} {
		client.WithHeader(telegrambot.SecretHeader, secret).
			PostBody("/telegram/main/webhook", "text/plain", []byte(body)).
			AssertOK()
	}

	bot.AssertNothingSent()
	client.AssertReported(telegrambot.ErrBadUpdate)
}
