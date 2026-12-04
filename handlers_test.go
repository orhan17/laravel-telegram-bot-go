package telegrambot_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"

	telegrambot "github.com/orhan17/laravel-telegram-bot-go"
	"github.com/orhan17/laravel-telegram-bot-go/telegrambottest"
)

// recorder returns handlers that record which of them ran.
func recorder(ran *[]string, types ...string) []telegrambot.Handler {
	handlers := make([]telegrambot.Handler, len(types))
	for i, updateType := range types {
		handlers[i] = telegrambot.On(updateType, func(c *telegrambot.Context) error {
			*ran = append(*ran, updateType)
			return nil
		})
	}

	return handlers
}

func TestHandlersRunByUpdateType(t *testing.T) {
	types := []string{"*", "message", "message.text", "message.photo", "edited_message", "callback_query", "inline_query", "message_reaction"}
	for update, want := range map[string]string{
		startUpdate:    "*",
		textUpdate:     "*,message,message.text",
		photoUpdate:    "*",
		callbackUpdate: "*,callback_query",
		editedUpdate:   "*,edited_message",
		inlineUpdate:   "*,inline_query",
		reactionUpdate: "*,message_reaction",
	} {
		var ran []string
		client := newApp(t, withCommands(start), withHandlers(recorder(&ran, types...)...))
		fake(t, client)

		post(client, "main", update).AssertOK()

		if got := strings.Join(ran, ","); got != want {
			t.Errorf("%s ran %q, want %q", update[:40], got, want)
		}
	}
}

func TestAPhotoWithoutACommandRunsThePhotoHandler(t *testing.T) {
	var ran []string
	client := newApp(t, withHandlers(recorder(&ran, "message.photo", "message.text")...))
	fake(t, client)

	post(client, "main", strings.Replace(photoUpdate, `"caption_entities":[{"offset":0,"length":6,"type":"bot_command"}]`, `"caption_entities":[]`, 1)).AssertOK()

	if !slices.Equal(ran, []string{"message.photo"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestEditedCommandsDoNotRunAgain(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)

	post(client, "main", editedUpdate).AssertOK()

	bot.AssertNothingSent()
}

func TestABotsOwnHandlersRunAfterTheShared(t *testing.T) {
	var ran []string
	client := newApp(t, withHandlers(recorder(&ran, "message")...), func(cfg *telegrambot.Config) {
		support := cfg.Bots["support"]
		support.Handlers = []telegrambot.Handler{telegrambot.OnMessage(func(c *telegrambot.Context) error {
			ran = append(ran, "support:"+c.Bot.Name())
			return nil
		})}
		cfg.Bots["support"] = support
	})
	fake(t, client)

	post(client, "main", textUpdate).AssertOK()
	post(client, "support", textUpdate).AssertOK()

	if got := strings.Join(ran, ","); got != "message,message,support:support" {
		t.Fatalf("ran %q", got)
	}
}

func TestACallbackQueryCanBeAnswered(t *testing.T) {
	client := newApp(t, withHandlers(telegrambot.OnCallbackQuery(func(c *telegrambot.Context) error {
		id, ok := strings.CutPrefix(c.Update.CallbackQuery.Data, "delete:")
		if !ok {
			return errors.New("unexpected data")
		}
		if err := c.AnswerCallbackQuery(telegrambot.Params{"text": "Deleted " + id}); err != nil {
			return err
		}
		_, err := c.Bot.EditMessageText(c, telegrambot.Params{"chat_id": c.Chat().ID, "message_id": c.Message().MessageID, "text": "Deleted."})
		return err
	})))
	bot := fake(t, client)

	post(client, "main", callbackUpdate).AssertOK().AssertNothingReported()

	bot.AssertSent("answerCallbackQuery", func(c telegrambottest.Call) bool {
		return c.String("callback_query_id") == "4382bfdwdsb323b2d9" && c.String("text") == "Deleted 42"
	})
	bot.AssertSent("editMessageText", func(c telegrambottest.Call) bool {
		return c.String("chat_id") == "1111111" && c.String("message_id") == "1368"
	})
}

func TestRepliesWithoutAChatFail(t *testing.T) {
	var errs []error
	client := newApp(t, withHandlers(telegrambot.OnInlineQuery(func(c *telegrambot.Context) error {
		_, err := c.Reply("hi")
		errs = append(errs, err, c.ReplyWithChatAction("typing"), c.AnswerCallbackQuery())
		return nil
	})))
	bot := fake(t, client)

	post(client, "main", inlineUpdate).AssertOK()

	if len(errs) != 3 || !errors.Is(errs[0], telegrambot.ErrNoChat) || !errors.Is(errs[1], telegrambot.ErrNoChat) || errs[2] == nil {
		t.Fatalf("errs = %v", errs)
	}
	bot.AssertNothingSent()
}

func TestRepliesGoToTheForumTopic(t *testing.T) {
	client := newApp(t, withCommands(telegrambot.NewCommand("report", "Report", func(c *telegrambot.Context) error {
		if err := c.ReplyWithChatAction("upload_document"); err != nil {
			return err
		}
		_, err := c.ReplyWithDocument(telegrambot.FileData([]byte("a,b"), "report.csv"), telegrambot.Params{"caption": "Report"})
		return err
	})))
	bot := fake(t, client)

	post(client, "main", `{"update_id":1,"message":{"message_id":9,"message_thread_id":77,"is_topic_message":true,"from":{"id":1,"is_bot":false,"first_name":"A"},"chat":{"id":-100123,"title":"Team","type":"supergroup","is_forum":true},"date":1,"text":"/report","entities":[{"offset":0,"length":7,"type":"bot_command"}]}}`).AssertOK().AssertNothingReported()

	bot.AssertSent("sendChatAction", func(c telegrambottest.Call) bool {
		return c.String("chat_id") == "-100123" && c.String("message_thread_id") == "77" && c.String("action") == "upload_document"
	})
	bot.AssertSent("sendDocument", func(c telegrambottest.Call) bool {
		return c.String("chat_id") == "-100123" && c.String("message_thread_id") == "77" && c.String("caption") == "Report" &&
			len(c.Files) == 1 && c.Files[0].Field == "document" && c.Files[0].Name == "report.csv" && string(c.Files[0].Contents) == "a,b"
	})
}

func TestEveryUpdateDispatchesUpdateReceived(t *testing.T) {
	client := newApp(t, withCommands(start))
	fake(t, client)
	dispatched := eventtest.New(client)

	post(client, "main", startUpdate).AssertOK()
	post(client, "support", callbackUpdate).AssertOK()

	dispatched.AssertDispatchedTimes[telegrambot.UpdateReceived](2)
	dispatched.AssertDispatched(func(e telegrambot.UpdateReceived) bool {
		return e.Bot == "main" && e.Update.UpdateID == 10000 && e.Update.Message.Text == "/start"
	})
	dispatched.AssertDispatched(func(e telegrambot.UpdateReceived) bool {
		return e.Bot == "support" && e.Update.Type() == "callback_query"
	})
}

func TestAFailingListenerDoesNotStopTheCommands(t *testing.T) {
	errListener := errors.New("the listener failed")
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{telegrambot.New(withCommands(start))},
		Listeners: []laravel.Listener{laravel.Listen(func(context.Context, telegrambot.UpdateReceived) error {
			return errListener
		})},
	}, env(nil))
	bot := fake(t, client)

	post(client, "main", startUpdate).AssertOK().AssertReported(errListener)

	bot.AssertSentTimes("sendMessage", 1)
}

func TestHandleUpdateCanBeCalledDirectly(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)
	tg := telegrambot.From(client.Context())

	update := telegrambottest.TextUpdate(42, "/start@AcmeBot now")
	tg.Bot("").HandleUpdate(client.Context(), update)
	tg.Bot("").HandleUpdate(client.Context(), nil)
	tg.Bot("missing").HandleUpdate(client.Context(), update)

	bot.AssertSentTimes("sendMessage", 1)
	bot.AssertSent("sendMessage", func(c telegrambottest.Call) bool { return c.String("chat_id") == "42" })
	client.AssertReported(telegrambot.ErrUnknownBot)
}

func TestTheSupportBotHasItsOwnWebhookAndCommands(t *testing.T) {
	client := newApp(t, func(cfg *telegrambot.Config) {
		support := cfg.Bots["support"]
		support.Commands = []telegrambot.Command{telegrambot.NewCommand("start", "Talk to support", func(c *telegrambot.Context) error {
			_, err := c.Reply("How can we help?")
			return err
		})}
		cfg.Bots["support"] = support
	}, withCommands(start))
	bot := fake(t, client)
	mainSecret := telegrambot.From(client.Context()).Bot("main").WebhookSecret()

	post(client, "support", startUpdate).AssertOK()
	post(client, "main", startUpdate).AssertOK()
	client.WithHeader(telegrambot.SecretHeader, mainSecret).PostBody("/telegram/support/webhook", "application/json", []byte(startUpdate)).AssertForbidden()

	calls := bot.Calls("sendMessage")
	if len(calls) != 2 || calls[0].Bot != "support" || calls[0].String("text") != "How can we help?" || calls[1].Bot != "main" || calls[1].String("text") != "Welcome, Test!" {
		t.Fatalf("calls = %+v", calls)
	}
	if username := telegrambot.From(client.Context()).Bot("support").Username(); username != "AcmeSupportBot" {
		t.Fatalf("username = %q", username)
	}
}
