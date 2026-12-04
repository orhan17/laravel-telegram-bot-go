package telegrambot_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/httpclient"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	telegrambot "github.com/orhan17/laravel-telegram-bot-go"
	"github.com/orhan17/laravel-telegram-bot-go/telegrambottest"
)

// apiServer is a Bot API server that answers with answer and records the
// paths it was asked for.
func apiServer(t *testing.T, status int, answer string) (*httptest.Server, func() []string) {
	t.Helper()
	var (
		mu    sync.Mutex
		paths []string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)

	return server, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), paths...)
	}
}

// TestTheTokenStaysOutOfErrorsAndHooks calls a real server with an
// application client that turns failed responses into errors and records
// every response, as an application may configure it.
func TestTheTokenStaysOutOfErrorsAndHooks(t *testing.T) {
	server, paths := apiServer(t, http.StatusForbidden, `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`)
	var (
		mu   sync.Mutex
		seen []string
	)
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{telegrambot.New()},
		HTTP: func(c *httpclient.Client) *httpclient.Client {
			return c.EnsureSuccessful().AfterResponse(func(res *httpclient.Response) {
				mu.Lock()
				defer mu.Unlock()
				seen = append(seen, res.URL.String())
			})
		},
	}, env(map[string]string{"TELEGRAM_API_BASE_URL": server.URL + "/"}))

	_, err := telegrambot.From(client.Context()).Bot("main").SendMessage(client.Context(), telegrambot.Params{"chat_id": 42, "text": "Hi"})

	if got := paths(); len(got) != 1 || got[0] != "/bot"+token+"/sendMessage" {
		t.Fatalf("the server got %q", got)
	}
	failure, ok := errors.AsType[*telegrambot.Error](err)
	if !ok || !failure.Blocked() || !failure.Permanent() || failure.Bot != "main" || failure.Method != "sendMessage" {
		t.Fatalf("err = %v (%T), want a blocked *telegrambot.Error", err, err)
	}
	if strings.Contains(err.Error(), token) || err.Error() != "telegram: sendMessage of the main bot failed with 403: Forbidden: bot was blocked by the user" {
		t.Fatalf("err = %v", err)
	}
	if len(seen) != 1 || strings.Contains(seen[0], token) || !strings.HasSuffix(seen[0], "/bot/sendMessage") {
		t.Fatalf("the hook saw %q", seen)
	}
}

func TestATransportErrorLeavesTheTokenOut(t *testing.T) {
	server, _ := apiServer(t, http.StatusOK, `{}`)
	server.Close()
	client := newAppWith(t, env(map[string]string{"TELEGRAM_API_BASE_URL": server.URL}))
	bot := telegrambot.From(client.Context()).Bot("main")

	_, err := bot.GetMe(client.Context())
	if err == nil || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "AAH-test") {
		t.Fatalf("err = %v", err)
	}
	_, err = bot.DownloadFile(client.Context(), "photos/file_1.jpg")
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("download err = %v", err)
	}
}

func TestTheHTTPClientFakeSeesNoToken(t *testing.T) {
	client := newApp(t)
	api := httpclienttest.New(client).Respond("api.telegram.org/*", httpclienttest.JSON(map[string]any{
		"ok": true, "result": map[string]any{"id": 123456789, "is_bot": true, "first_name": "Acme", "username": "AcmeBot"},
	}))

	me, err := telegrambot.From(client.Context()).Bot("main").GetMe(client.Context())
	if err != nil || me.Username != "AcmeBot" || me.ID != 123456789 || !me.IsBot {
		t.Fatalf("me = %+v, err = %v", me, err)
	}
	api.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == "https://api.telegram.org/bot/getMe" && !strings.Contains(req.URL, token)
	})
}

func TestTooManyRequestsWaitsOnce(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)
	calls := 0
	bot.RespondWith("sendMessage", func(telegrambottest.Call) (any, error) {
		if calls++; calls == 1 {
			return nil, &telegrambot.Error{Code: http.StatusTooManyRequests, Description: "Too Many Requests: retry after 1", RetryAfter: 1}
		}
		return map[string]any{"message_id": 9, "date": 1, "chat": map[string]any{"id": 1, "type": "private"}}, nil
	})

	started := time.Now()
	message, err := telegrambot.From(client.Context()).Default().SendMessage(client.Context(), telegrambot.Params{"chat_id": 1, "text": "Hi"})
	if err != nil || message.MessageID != 9 || time.Since(started) < time.Second {
		t.Fatalf("message = %+v, err = %v after %s", message, err, time.Since(started))
	}
	bot.AssertSentTimes("sendMessage", 2)
}

func TestALongWaitOrASecondTooManyRequestsFails(t *testing.T) {
	client := newApp(t, func(cfg *telegrambot.Config) { cfg.MaxRetryAfter = time.Second })
	bot := fake(t, client)
	bot.RespondWith("sendMessage", func(telegrambottest.Call) (any, error) {
		return nil, &telegrambot.Error{Code: http.StatusTooManyRequests, Description: "Too Many Requests", RetryAfter: 2}
	})
	bot.RespondWith("sendDice", func(telegrambottest.Call) (any, error) {
		return nil, &telegrambot.Error{Code: http.StatusTooManyRequests, Description: "Too Many Requests", RetryAfter: 1}
	})
	main := telegrambot.From(client.Context()).Default()

	_, err := main.SendMessage(client.Context(), telegrambot.Params{"chat_id": 1, "text": "Hi"})
	if failure, ok := errors.AsType[*telegrambot.Error](err); !ok || failure.RetryAfter != 2 || failure.Permanent() {
		t.Fatalf("err = %v", err)
	}
	_, err = main.SendDice(client.Context(), telegrambot.Params{"chat_id": 1})
	if failure, ok := errors.AsType[*telegrambot.Error](err); !ok || failure.Code != 429 {
		t.Fatalf("err = %v", err)
	}
	bot.AssertSentTimes("sendMessage", 1)
	bot.AssertSentTimes("sendDice", 2)
}

func TestAnUnknownBotOrMethodSendsNothing(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)
	tg := telegrambot.From(client.Context())

	if _, err := tg.Bot("nobody").GetMe(client.Context()); !errors.Is(err, telegrambot.ErrUnknownBot) {
		t.Fatalf("err = %v", err)
	}
	if _, err := tg.Bot("nobody").DownloadFile(client.Context(), "a"); !errors.Is(err, telegrambot.ErrUnknownBot) {
		t.Fatalf("err = %v", err)
	}
	if _, err := tg.Bot("nobody").WebhookURL(client.Context()); !errors.Is(err, telegrambot.ErrUnknownBot) {
		t.Fatalf("err = %v", err)
	}
	for _, method := range []string{"", "../getMe", "getMe?x=1", "get Me", "getMe/../x"} {
		if _, err := tg.Default().Call[bool](client.Context(), method, nil); err == nil {
			t.Fatalf("%q was called", method)
		}
	}
	for _, path := range []string{"", "/", "../secret", "photos/../../x"} {
		if _, err := tg.Default().DownloadFile(client.Context(), path); err == nil {
			t.Fatalf("%q was downloaded", path)
		}
	}
	bot.AssertNothingSent()
	if got := tg.Bots(); len(got) != 2 || got[0] != "main" || got[1] != "support" {
		t.Fatalf("bots = %v", got)
	}
}

func TestFilesUploadOrGoByReference(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)
	main := telegrambot.From(client.Context()).Default()
	path := filepath.Join(t.TempDir(), "chart.png")
	if err := os.WriteFile(path, []byte("PNG"), 0o600); err != nil {
		t.Fatal(err)
	}
	keyboard := telegrambot.InlineKeyboard{{telegrambot.CallbackButton("Yes", "yes"), telegrambot.URLButton("Docs", "https://example.com")}}

	if _, err := main.SendPhoto(client.Context(), telegrambot.Params{"chat_id": 1, "photo": telegrambot.FilePath(path), "reply_markup": keyboard, "caption": "Chart"}); err != nil {
		t.Fatal(err)
	}
	bot.AssertSent("sendPhoto", func(c telegrambottest.Call) bool {
		markup, _ := c.Params["reply_markup"].(map[string]any)
		rows, _ := markup["inline_keyboard"].([]any)
		return len(c.Files) == 1 && c.Files[0].Field == "photo" && c.Files[0].Name == "chart.png" && string(c.Files[0].Contents) == "PNG" &&
			c.String("chat_id") == "1" && c.String("caption") == "Chart" && len(rows) == 1
	})

	if _, err := main.SendDocument(client.Context(), telegrambot.Params{"chat_id": 1, "document": telegrambot.FileURL("https://example.com/a.pdf"), "thumbnail": telegrambot.FileID("AgAD")}); err != nil {
		t.Fatal(err)
	}
	bot.AssertSent("sendDocument", func(c telegrambottest.Call) bool {
		return len(c.Files) == 0 && c.String("document") == "https://example.com/a.pdf" && c.String("thumbnail") == "AgAD"
	})

	file := telegrambot.FileData([]byte("GIF"), "a.gif")
	if _, err := main.SendMediaGroup(client.Context(), telegrambot.Params{"chat_id": 1, "media": []telegrambot.Params{
		{"type": "photo", "media": file.As("b.gif")},
		{"type": "photo", "media": telegrambot.FileID("AgAD")},
		{"type": "photo", "media": &file},
	}}); err != nil {
		t.Fatal(err)
	}
	bot.AssertSent("sendMediaGroup", func(c telegrambottest.Call) bool {
		media, _ := c.Params["media"].([]any)
		first, _ := media[0].(map[string]any)
		second, _ := media[1].(map[string]any)
		third, _ := media[2].(map[string]any)
		return len(c.Files) == 2 && c.Files[0].Field == "file0" && c.Files[0].Name == "b.gif" && c.Files[1].Field == "file1" &&
			first["media"] == "attach://file0" && second["media"] == "AgAD" && third["media"] == "attach://file1"
	})
}

func TestAnEmptyFileFailsBeforeSending(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)
	main := telegrambot.From(client.Context()).Default()

	for _, params := range []telegrambot.Params{
		{"photo": telegrambot.InputFile{}},
		{"photo": telegrambot.FileData(nil, "")},
		{"photo": telegrambot.FileData([]byte("x"), "")},
		{"media": []any{map[string]any{"media": telegrambot.InputFile{}}}},
		{"media": []telegrambot.Params{{"media": telegrambot.InputFile{}}}},
		{"media": []map[string]any{{"media": telegrambot.InputFile{}}}},
		{"x": func() {}},
		{"x": []any{func() {}}},
	} {
		if _, err := main.SendPhoto(client.Context(), params); err == nil {
			t.Fatalf("%v was sent", params)
		}
	}
	var nilFile *telegrambot.InputFile
	if _, err := main.SendMessage(client.Context(), telegrambot.Params{"chat_id": 1, "text": "x", "photo": nilFile}); err != nil {
		t.Fatal(err)
	}
	bot.AssertSentTimes("sendPhoto", 0)
}

func TestDownloadingAFile(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client).File("photos/file_1.jpg", []byte("JPEG"))
	main := telegrambot.From(client.Context()).Default()

	file, err := main.GetFile(client.Context(), "AgAD")
	if err != nil || file.FilePath != "files/AgAD" {
		t.Fatalf("file = %+v, err = %v", file, err)
	}
	data, err := main.DownloadFile(client.Context(), "/photos/file_1.jpg")
	if err != nil || string(data) != "JPEG" {
		t.Fatalf("data = %q, err = %v", data, err)
	}
	if _, err := main.DownloadFile(client.Context(), "photos/missing.jpg"); err == nil {
		t.Fatal("a missing file downloaded")
	} else if failure, ok := errors.AsType[*telegrambot.Error](err); !ok || failure.Code != 404 {
		t.Fatalf("err = %v", err)
	}
	bot.AssertSentTimes("downloadFile", 2)
}

func TestDownloadsPutTheTokenInThePathOnlyOnTheWayOut(t *testing.T) {
	server, paths := apiServer(t, http.StatusOK, "JPEG")
	client := newAppWith(t, env(map[string]string{"TELEGRAM_API_BASE_URL": server.URL}))

	data, err := telegrambot.From(client.Context()).Default().DownloadFile(client.Context(), "photos/file_1.jpg")
	if err != nil || string(data) != "JPEG" {
		t.Fatalf("data = %q, err = %v", data, err)
	}
	if got := paths(); len(got) != 1 || got[0] != "/file/bot"+token+"/photos/file_1.jpg" {
		t.Fatalf("paths = %q", got)
	}
}

func TestTheBotAPIAnswersAreDecoded(t *testing.T) {
	for name, test := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"not JSON":         {200, "<html>", "telegram: getMe of the main bot failed with 200: the response is not JSON"},
		"not JSON, failed": {502, "<html>", "telegram: getMe of the main bot failed with 502: Bad Gateway"},
		"ok false":         {200, `{"ok":false,"description":"Unauthorized"}`, "telegram: getMe of the main bot failed with 200: Unauthorized"},
		"ok but failed":    {500, `{"ok":true,"result":{}}`, "telegram: getMe of the main bot failed with 500: "},
		"wrong result":     {200, `{"ok":true,"result":"me"}`, "telegram: the getMe result doesn't decode"},
	} {
		t.Run(name, func(t *testing.T) {
			server, _ := apiServer(t, test.status, test.body)
			client := newAppWith(t, env(map[string]string{"TELEGRAM_API_BASE_URL": server.URL}))

			_, err := telegrambot.From(client.Context()).Default().GetMe(client.Context())
			if err == nil || !strings.HasPrefix(err.Error(), test.want) {
				t.Fatalf("err = %v, want %q", err, test.want)
			}
		})
	}
}

func TestAMigratedGroupNamesItsNewID(t *testing.T) {
	server, _ := apiServer(t, 400, `{"ok":false,"error_code":400,"description":"Bad Request: group chat was upgraded to a supergroup chat","parameters":{"migrate_to_chat_id":-1001234567890}}`)
	client := newAppWith(t, env(map[string]string{"TELEGRAM_API_BASE_URL": server.URL}))

	_, err := telegrambot.From(client.Context()).Default().SendMessage(client.Context(), telegrambot.Params{"chat_id": -123, "text": "x"})
	if failure, ok := errors.AsType[*telegrambot.Error](err); !ok || failure.MigrateToChatID != -1001234567890 || failure.Blocked() {
		t.Fatalf("err = %v", err)
	}
}

func TestEditingAnInlineMessageReturnsNoMessage(t *testing.T) {
	client := newApp(t)
	fake(t, client)
	main := telegrambot.From(client.Context()).Default()

	message, err := main.EditMessageText(client.Context(), telegrambot.Params{"inline_message_id": "AAA", "text": "x"})
	if err != nil || message != nil {
		t.Fatalf("message = %+v, err = %v", message, err)
	}
	message, err = main.EditMessageCaption(client.Context(), telegrambot.Params{"chat_id": 5, "message_id": 3, "caption": "y"})
	if err != nil || message == nil || message.MessageID != 3 || message.Chat.ID != 5 || message.Caption != "y" {
		t.Fatalf("message = %+v, err = %v", message, err)
	}
}

func TestTheTypedMethodsCallTheirMethod(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)
	ctx := client.Context()
	main := telegrambot.From(ctx).Default()
	p := telegrambot.Params{"chat_id": 1}

	main.ForwardMessage(ctx, p)
	main.CopyMessage(ctx, p)
	main.SendAudio(ctx, p)
	main.SendVideo(ctx, p)
	main.SendAnimation(ctx, p)
	main.SendVoice(ctx, p)
	main.SendVideoNote(ctx, p)
	main.SendSticker(ctx, p)
	main.SendLocation(ctx, p)
	main.SendVenue(ctx, p)
	main.SendContact(ctx, p)
	main.SendPoll(ctx, p)
	main.SendChatAction(ctx, p)
	main.EditMessageReplyMarkup(ctx, p)
	main.DeleteMessage(ctx, p)
	main.AnswerCallbackQuery(ctx, p)
	main.AnswerInlineQuery(ctx, p)
	main.GetChat(ctx, 1)
	main.GetMyCommands(ctx, nil)
	main.GetUpdates(ctx, nil)

	var methods []string
	for _, call := range bot.Calls("") {
		methods = append(methods, call.Method)
	}
	want := "forwardMessage copyMessage sendAudio sendVideo sendAnimation sendVoice sendVideoNote sendSticker sendLocation sendVenue sendContact sendPoll sendChatAction editMessageReplyMarkup deleteMessage answerCallbackQuery answerInlineQuery getChat getMyCommands getUpdates"
	if got := strings.Join(methods, " "); got != want {
		t.Fatalf("methods = %s", got)
	}
}
