package telegrambot_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/httpclient"
	"go.laravel.com/laraveltest"

	telegrambot "github.com/orhan17/laravel-telegram-bot-go"
	"github.com/orhan17/laravel-telegram-bot-go/telegrambottest"
)

// A handler's error may quote the token, as a wrapped URL error does. The
// report leaves it out.
func TestReportedErrorsLeaveTheTokenOut(t *testing.T) {
	client := newApp(t, withHandlers(telegrambot.OnMessage(func(*telegrambot.Context) error {
		return errors.New("calling https://api.telegram.org/bot" + token + "/getMe failed")
	})))
	fake(t, client)

	post(client, "main", textUpdate).AssertOK().
		AssertReportedWhere(func(err *telegrambot.HandlerError) bool { return true }).
		AssertReportedWhere(func(err error) bool {
			return strings.Contains(err.Error(), "/bot<token>/getMe") && !strings.Contains(err.Error(), token)
		})
}

func TestAPanicWithAnErrorKeepsTheError(t *testing.T) {
	client := newApp(t, withHandlers(telegrambot.OnMessage(func(*telegrambot.Context) error { panic(errBroken) })))
	fake(t, client)

	post(client, "main", textUpdate).AssertOK().AssertReported(errBroken)
}

func TestTheSmallerHelpers(t *testing.T) {
	var ran []string
	record := func(name string) telegrambot.HandlerFunc {
		return func(c *telegrambot.Context) error {
			ran = append(ran, name)
			return nil
		}
	}
	path := filepath.Join(t.TempDir(), "chart.png")
	if err := os.WriteFile(path, []byte("PNG"), 0o600); err != nil {
		t.Fatal(err)
	}
	client := newApp(t,
		withCommands(
			telegrambot.NewCommand("photo", "Send a photo", func(c *telegrambot.Context) error {
				_, err := c.ReplyWithPhoto(telegrambot.FilePath(path).As("renamed.png"), telegrambot.Params{"caption": c.Arguments})
				return err
			}),
			telegrambot.NewCommand("nothing", "Do nothing", nil),
		),
		withHandlers(
			telegrambot.OnEditedMessage(record("edited")),
			telegrambot.OnChannelPost(record("post")),
			telegrambot.OnMyChatMember(record("member")),
		),
	)
	bot := fake(t, client)

	post(client, "main", privateCommand("/photo Q3 chart", 6)).AssertOK()
	post(client, "main", privateCommand("/nothing", 8)).AssertOK()
	post(client, "main", editedUpdate).AssertOK()
	post(client, "main", `{"update_id":1,"channel_post":{"message_id":1,"chat":{"id":-100,"title":"News","type":"channel"},"date":1,"text":"x"}}`).AssertOK()
	post(client, "main", `{"update_id":2,"my_chat_member":{"chat":{"id":5,"type":"private"},"from":{"id":5,"is_bot":false,"first_name":"A"},"date":1,"old_chat_member":{"status":"member"},"new_chat_member":{"status":"kicked"}}}`).AssertOK()

	if strings.Join(ran, ",") != "edited,post,member" {
		t.Fatalf("ran %v", ran)
	}
	bot.AssertSent("sendPhoto", func(c telegrambottest.Call) bool {
		return len(c.Files) == 1 && c.Files[0].Name == "renamed.png" && c.String("caption") == "Q3 chart"
	})
	client.AssertNothingReported()
	client.Command("list").AssertSuccessful().
		AssertOutputContains("Handle a bot's updates by long polling").
		AssertOutputContains("Put a bot's commands in Telegram's command menu").
		AssertOutputContains("Set up, remove or show a bot's webhook")
}

func TestEntityTextReadsTheCaptionWithoutText(t *testing.T) {
	entity := telegrambot.MessageEntity{Type: "bold", Offset: 2, Length: 2}
	if got := (&telegrambot.Message{Text: "👋 hi there", Caption: "no"}).EntityText(telegrambot.MessageEntity{Type: "bold", Offset: 3, Length: 2}); got != "hi" {
		t.Fatalf("text: %q", got)
	}
	if got := (&telegrambot.Message{Caption: "a bold"}).EntityText(entity); got != "bo" {
		t.Fatalf("caption: %q", got)
	}
	if got := (&telegrambot.Message{Text: "a"}).EntityText(entity); got != "" {
		t.Fatalf("outside: %q", got)
	}
}

// A reply thread in a group has a thread ID too, but only a forum topic
// takes one in sendMessage.
func TestRepliesInAReplyThreadStayInTheChat(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)

	post(client, "main", `{"update_id":1,"message":{"message_id":9,"message_thread_id":5,"from":{"id":1,"is_bot":false,"first_name":"A"},"chat":{"id":-100123,"title":"Team","type":"supergroup"},"date":1,"text":"/start","entities":[{"offset":0,"length":6,"type":"bot_command"}]}}`).AssertOK()

	bot.AssertSent("sendMessage", func(c telegrambottest.Call) bool { return c.Params["message_thread_id"] == nil })
}

// Telegram counts a description's characters, not its bytes.
func TestADescriptionOf256CharactersFits(t *testing.T) {
	long := strings.Repeat("é", 256)
	client := newApp(t, withCommands(telegrambot.NewCommand("long", long, noop)))

	if menu := telegrambot.From(client.Context()).Default().MenuCommands(); menu[0].Description != long {
		t.Fatalf("menu = %+v", menu)
	}
}

// Long polling waits longer than an application's HTTP timeout may allow,
// so getUpdates gets a timeout of its own.
func TestLongPollingOutlastsTheHTTPTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(1200 * time.Millisecond)
		w.Write([]byte(`{"ok":true,"result":[]}`))
	}))
	t.Cleanup(server.Close)
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{telegrambot.New()},
		HTTP:     func(c *httpclient.Client) *httpclient.Client { return c.Timeout(100 * time.Millisecond) },
	}, env(map[string]string{"TELEGRAM_API_BASE_URL": server.URL}))
	main := telegrambot.From(client.Context()).Default()

	if _, err := main.GetUpdates(client.Context(), telegrambot.Params{"timeout": 1}); err != nil {
		t.Fatalf("long polling failed: %v", err)
	}
	if _, err := main.GetUpdates(client.Context(), nil); err == nil {
		t.Fatal("a short poll outlasted the application's timeout")
	}
}
