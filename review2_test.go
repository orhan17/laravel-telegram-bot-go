package telegrambot_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclient"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	telegrambot "github.com/orhan17/laravel-telegram-bot-go"
	"github.com/orhan17/laravel-telegram-bot-go/telegrambottest"
)

// The tests below cover the findings of the review of v0.1.0.

// tooManyRequests answers every call with 429 and a wait of seconds.
func tooManyRequests(seconds int) func(telegrambottest.Call) (any, error) {
	return func(telegrambottest.Call) (any, error) {
		return nil, &telegrambot.Error{Code: http.StatusTooManyRequests, Description: "Too Many Requests: retry after", RetryAfter: seconds}
	}
}

// A 429 wait that doesn't fit in the webhook's time fails the call at once,
// so Telegram gets its 200 OK before the route times out.
func TestTheWebhookDoesNotWaitPastItsTimeout(t *testing.T) {
	client := newApp(t, withCommands(start), func(cfg *telegrambot.Config) { cfg.WebhookTimeout = 2 * time.Second })
	bot := fake(t, client)
	bot.RespondWith("sendMessage", tooManyRequests(2))

	started := time.Now()
	post(client, "main", startUpdate).AssertOK().
		AssertReportedWhere(func(err *telegrambot.Error) bool {
			return err.Code == http.StatusTooManyRequests && err.RetryAfter == 2
		})

	if took := time.Since(started); took > time.Second {
		t.Fatalf("the webhook took %s", took)
	}
	bot.AssertSentTimes("sendMessage", 1)
}

// Outside the webhook, as in a queued job, the client still waits.
func TestA429WaitThatFitsTheDeadlineStillWaits(t *testing.T) {
	client := newApp(t, withCommands(start), func(cfg *telegrambot.Config) { cfg.WebhookTimeout = 5 * time.Second })
	bot := fake(t, client)
	calls := 0
	bot.RespondWith("sendMessage", func(c telegrambottest.Call) (any, error) {
		if calls++; calls == 1 {
			return tooManyRequests(1)(c)
		}
		return map[string]any{"message_id": 9, "date": 1, "chat": map[string]any{"id": 1, "type": "private"}}, nil
	})

	post(client, "main", startUpdate).AssertOK().AssertNothingReported()

	bot.AssertSentTimes("sendMessage", 2)
}

// Commands and handlers run with a deadline before the route's timeout,
// so a call that honours its context ends while Telegram still waits.
func TestWebhookHandlersRunWithADeadline(t *testing.T) {
	var (
		deadline time.Time
		ok       bool
	)
	client := newApp(t, withHandlers(telegrambot.OnMessage(func(c *telegrambot.Context) error {
		deadline, ok = c.Deadline()
		return nil
	})), func(cfg *telegrambot.Config) { cfg.WebhookTimeout = 2 * time.Second })
	fake(t, client)

	started := time.Now()
	post(client, "main", textUpdate).AssertOK()

	if left := deadline.Sub(started); !ok || left > 1900*time.Millisecond || left < 1500*time.Millisecond {
		t.Fatalf("deadline in %s, ok = %v", left, ok)
	}
	if got := telegrambot.From(client.Context()).Config().WebhookTimeout; got != 2*time.Second {
		t.Fatalf("WebhookTimeout = %s", got)
	}
}

func TestTheWebhookTimeoutDefaultsTo30Seconds(t *testing.T) {
	client := newApp(t)

	if got := telegrambot.From(client.Context()).Config().WebhookTimeout; got != 30*time.Second {
		t.Fatalf("WebhookTimeout = %s", got)
	}
	if telegrambot.DefaultWebhookTimeout != 30*time.Second {
		t.Fatalf("DefaultWebhookTimeout = %s", telegrambot.DefaultWebhookTimeout)
	}
}

// The route answers 503 when a handler ignores its context past the
// configured timeout, and a negative timeout leaves the route without one.
func TestTheWebhookRouteHasTheConfiguredTimeout(t *testing.T) {
	done := make(chan struct{}, 1)
	slow := telegrambot.OnMessage(func(c *telegrambot.Context) error {
		time.Sleep(1500 * time.Millisecond)
		done <- struct{}{}
		return nil
	})
	client := newApp(t, withHandlers(slow), func(cfg *telegrambot.Config) { cfg.WebhookTimeout = time.Second })
	fake(t, client)

	post(client, "main", textUpdate).AssertServiceUnavailable()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the handler didn't finish")
	}

	var ok bool
	unlimited := newApp(t, withHandlers(telegrambot.OnMessage(func(c *telegrambot.Context) error {
		_, ok = c.Deadline()
		return nil
	})), func(cfg *telegrambot.Config) { cfg.WebhookTimeout = -1 })
	fake(t, unlimited)

	post(unlimited, "main", textUpdate).AssertOK()
	if ok {
		t.Fatal("a webhook without a timeout gave its handlers a deadline")
	}
}

// messageTypes are the message types of the PHP SDK's Message::TYPES and
// a field of a message of each type, as Telegram sends it. An alias names
// the type it stands for.
var messageTypes = []struct{ name, field, alias string }{
	{"text", `"text":"hello"`, ""},
	{"audio", `"audio":{"file_id":"a","file_unique_id":"a","duration":1}`, ""},
	{"animation", `"animation":{"file_id":"a","file_unique_id":"a","width":1,"height":1,"duration":1},"document":{"file_id":"a","file_unique_id":"a"}`, ""},
	{"dice", `"dice":{"emoji":"🎲","value":3}`, ""},
	{"document", `"document":{"file_id":"a","file_unique_id":"a"}`, ""},
	{"game", `"game":{"title":"Snake","description":"A game","photo":[]}`, ""},
	{"photo", `"photo":[{"file_id":"a","file_unique_id":"a","width":1,"height":1}]`, ""},
	{"sticker", `"sticker":{"file_id":"a","file_unique_id":"a","type":"regular","width":1,"height":1}`, ""},
	{"video", `"video":{"file_id":"a","file_unique_id":"a","width":1,"height":1,"duration":1}`, ""},
	{"video_note", `"video_note":{"file_id":"a","file_unique_id":"a","length":1,"duration":1}`, ""},
	{"voice", `"voice":{"file_id":"a","file_unique_id":"a","duration":1}`, ""},
	{"contact", `"contact":{"phone_number":"+10000000000","first_name":"A"}`, ""},
	{"location", `"location":{"latitude":40.4,"longitude":49.8}`, ""},
	{"venue", `"location":{"latitude":40.4,"longitude":49.8},"venue":{"location":{"latitude":40.4,"longitude":49.8},"title":"Cafe","address":"Main St"}`, ""},
	{"poll", `"poll":{"id":"1","question":"Q","options":[],"total_voter_count":0,"is_closed":false,"is_anonymous":true,"type":"regular"}`, ""},
	{"new_chat_member", `"new_chat_participant":{"id":5,"is_bot":false,"first_name":"B"},"new_chat_member":{"id":5,"is_bot":false,"first_name":"B"},"new_chat_members":[{"id":5,"is_bot":false,"first_name":"B"}]`, "new_chat_members"},
	{"new_chat_members", `"new_chat_members":[{"id":5,"is_bot":false,"first_name":"B"}]`, "new_chat_member"},
	{"left_chat_member", `"left_chat_member":{"id":5,"is_bot":false,"first_name":"B"}`, ""},
	{"new_chat_title", `"new_chat_title":"Team"`, ""},
	{"new_chat_photo", `"new_chat_photo":[{"file_id":"a","file_unique_id":"a","width":1,"height":1}]`, ""},
	{"delete_chat_photo", `"delete_chat_photo":true`, ""},
	{"group_chat_created", `"group_chat_created":true`, ""},
	{"supergroup_chat_created", `"supergroup_chat_created":true`, ""},
	{"channel_chat_created", `"channel_chat_created":true`, ""},
	{"migrate_to_chat_id", `"migrate_to_chat_id":-1001234567890`, ""},
	{"migrate_from_chat_id", `"migrate_from_chat_id":-1234567890`, ""},
	{"pinned_message", `"pinned_message":{"message_id":1,"chat":{"id":1,"type":"private"},"date":1,"text":"x"}`, ""},
	{"invoice", `"invoice":{"title":"Box","description":"A box","start_parameter":"box","currency":"USD","total_amount":500}`, ""},
	{"successful_payment", `"successful_payment":{"currency":"USD","total_amount":500,"invoice_payload":"order-7","telegram_payment_charge_id":"tg-1","provider_payment_charge_id":"pr-1"}`, ""},
	{"passport_data", `"passport_data":{"data":[],"credentials":{"data":"d","hash":"h","secret":"s"}}`, ""},
	{"proximity_alert_triggered", `"proximity_alert_triggered":{"traveler":{"id":5,"is_bot":false,"first_name":"B"},"watcher":{"id":6,"is_bot":false,"first_name":"C"},"distance":10}`, ""},
	{"voice_chat_started", `"video_chat_started":{}`, "video_chat_started"},
	{"voice_chat_ended", `"video_chat_ended":{"duration":60}`, "video_chat_ended"},
	{"voice_chat_participants_invited", `"video_chat_participants_invited":{"users":[]}`, "video_chat_participants_invited"},
	{"video_chat_started", `"video_chat_started":{}`, "voice_chat_started"},
	{"video_chat_ended", `"video_chat_ended":{"duration":60}`, "voice_chat_ended"},
	{"video_chat_participants_invited", `"video_chat_participants_invited":{"users":[]}`, "voice_chat_participants_invited"},
	{"web_app_data", `"web_app_data":{"data":"d","button_text":"Open"}`, ""},
}

// Every message type the PHP SDK detects runs its message.X handler, and
// only that one.
func TestEveryMessageTypeOfThePHPSDKRunsItsHandler(t *testing.T) {
	var ran []string
	types := make([]string, len(messageTypes))
	for i, m := range messageTypes {
		types[i] = "message." + m.name
	}
	client := newApp(t, withHandlers(recorder(&ran, types...)...))
	fake(t, client)

	for _, m := range messageTypes {
		ran = nil
		post(client, "main", `{"update_id":1,"message":{"message_id":1,"chat":{"id":-100,"title":"Team","type":"supergroup"},"date":1,`+m.field+`}}`).AssertOK()

		want := []string{"message." + m.name}
		if m.alias != "" {
			want = append(want, "message."+m.alias)
		}
		slices.Sort(want)
		slices.Sort(ran)
		if !slices.Equal(ran, want) {
			t.Errorf("%s: ran %v, want %v", m.name, ran, want)
		}
	}
	client.AssertNothingReported()
}

func TestTheNewMessageFieldsDecode(t *testing.T) {
	update, err := telegrambot.ParseUpdate([]byte(`{"update_id":1,"message":{"message_id":1,"chat":{"id":-100,"type":"group"},"date":1,"migrate_to_chat_id":-1001234567890,"successful_payment":{"currency":"USD","total_amount":500,"invoice_payload":"order-7","telegram_payment_charge_id":"tg-1","provider_payment_charge_id":"pr-1"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	m := update.Message
	if m.MigrateToChatID != -1001234567890 || m.SuccessfulPayment == nil || m.SuccessfulPayment.InvoicePayload != "order-7" || m.SuccessfulPayment.TotalAmount != 500 ||
		m.SuccessfulPayment.TelegramPaymentChargeID != "tg-1" || m.SuccessfulPayment.Currency != "USD" {
		t.Fatalf("message = %+v", m)
	}
}

// A message type the package doesn't detect would never run its handler,
// so the application refuses to start.
func TestAnUnknownMessageTypeStopsTheApplication(t *testing.T) {
	valid := map[string]string{"TELEGRAM_BOT_TOKEN": token}
	for _, handlerType := range []string{"message.typo_type", "message.successful_payments", "edited_message.photos", "callback_query.nothing"} {
		err := startupError(valid, withHandlers(telegrambot.On(handlerType, noop)))
		if err == nil || !strings.Contains(err.Error(), handlerType) || !strings.Contains(err.Error(), "isn't a message type") {
			t.Errorf("%s: err = %v", handlerType, err)
		}
	}
	err := startupError(valid, func(cfg *telegrambot.Config) {
		bot := cfg.Bots["main"]
		bot.Handlers = []telegrambot.Handler{telegrambot.On("message.typo", noop)}
		cfg.Bots["main"] = bot
	})
	if err == nil || !strings.Contains(err.Error(), "the handlers of the main bot") {
		t.Errorf("a bot's own handler: err = %v", err)
	}
	for _, m := range messageTypes {
		if err := startupError(valid, withHandlers(telegrambot.On("channel_post."+m.name, noop))); err != nil {
			t.Errorf("%s: %v", m.name, err)
		}
	}
	if err := startupError(valid, withHandlers(telegrambot.On("message_reaction", noop))); err != nil {
		t.Errorf("an update type without a message type: %v", err)
	}
}

// mode is a command whose pattern validates its input.
var mode = telegrambot.NewCommand("mode", "Set the mode", func(c *telegrambot.Context) error {
	_, err := c.Reply("mode=" + c.Arg("mode") + " n=" + c.Arg("n"))
	return err
}).WithPattern(`{mode: on|off} {n: \d+}`)

// An argument ends at a space or the end of the text, and patterns ignore
// case, as in the PHP SDK.
func TestPatternArgumentsAreWholeWordsAndIgnoreCase(t *testing.T) {
	for text, want := range map[string]string{
		"/mode on 3":      "mode=on n=3",
		"/mode onward 3":  "mode= n=",
		"/mode on 3abc":   "mode=on n=",
		"/mode ON 3":      "mode=ON n=3",
		"/mode off\n12":   "mode=off n=12",
		"/mode Off 12 34": "mode=Off n=12",
	} {
		t.Run(text, func(t *testing.T) {
			client := newApp(t, withCommands(mode))
			bot := fake(t, client)

			post(client, "main", privateCommand(strings.ReplaceAll(text, "\n", `\n`), 5)).AssertOK()

			if got := replies(bot); len(got) != 1 || got[0] != want {
				t.Fatalf("replies = %q, want %q", got, want)
			}
		})
	}
}

const badUpdate = `{"update_id":10009,"message":{"message_id":"x","chat":{"id":1,"type":"private"},"date":1}}`

// One update that doesn't decode leaves the others in the batch.
func TestGetUpdatesKeepsTheUpdatesThatDecode(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)
	bot.Respond("getUpdates", pollUpdates(startUpdate, badUpdate, textUpdate))

	updates, err := telegrambot.From(client.Context()).Default().GetUpdates(client.Context(), nil)

	if len(updates) != 2 || updates[0].UpdateID != 10000 || updates[1].UpdateID != 10001 {
		t.Fatalf("updates = %+v", updates)
	}
	bad, ok := errors.AsType[*telegrambot.BadUpdateError](err)
	if !errors.Is(err, telegrambot.ErrBadUpdate) || !ok || bad.UpdateID != 10009 || !strings.Contains(bad.Error(), "update 10009") {
		t.Fatalf("err = %v", err)
	}
}

// Telegram's answer may hold an update that json/v2 rejects as a whole,
// with invalid UTF-8 or a duplicate name. The others still decode.
func TestGetUpdatesSurvivesInvalidJSONText(t *testing.T) {
	// The update IDs come last, after what json/v2 rejects.
	body := "{\"ok\":true,\"result\":[" + textUpdate + ",{\"message\":{\"message_id\":1,\"chat\":{\"id\":1,\"type\":\"private\"},\"date\":1,\"text\":\"\xff\"},\"update_id\":20},{\"message\":{},\"message\":{},\"update_id\":21}]}"
	server, _ := apiServer(t, http.StatusOK, body)
	client := newAppWith(t, env(map[string]string{"TELEGRAM_API_BASE_URL": server.URL}))

	updates, err := telegrambot.From(client.Context()).Default().GetUpdates(client.Context(), nil)

	if len(updates) != 1 || updates[0].UpdateID != 10001 {
		t.Fatalf("updates = %+v, err = %v", updates, err)
	}
	var ids []int64
	joined, _ := err.(interface{ Unwrap() []error })
	if joined == nil {
		t.Fatalf("err = %v, want one error for each bad update", err)
	}
	for _, e := range joined.Unwrap() {
		if bad, ok := errors.AsType[*telegrambot.BadUpdateError](e); ok {
			ids = append(ids, bad.UpdateID)
		}
	}
	if !slices.Equal(ids, []int64{20, 21}) || strings.Contains(err.Error(), token) {
		t.Fatalf("err = %v", err)
	}
}

// telegram:poll reports an update that doesn't decode and moves past it.
func TestPollingMovesPastAnUpdateThatDoesNotDecode(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)
	calls := 0
	bot.RespondWith("getUpdates", func(telegrambottest.Call) (any, error) {
		if calls++; calls == 1 {
			return pollUpdates(startUpdate, badUpdate), nil
		}
		return []any{}, nil
	})

	client.Command("telegram:poll --once").AssertSuccessful().
		AssertErrorOutputContains("update 10009").
		AssertErrorOutputContains("Handled 1 updates.")

	client.AssertReported(telegrambot.ErrBadUpdate)
	bot.AssertReplied("Welcome, Test!")
	if polls := bot.Calls("getUpdates"); len(polls) != 2 || polls[1].String("offset") != "10010" {
		t.Fatalf("polls = %+v", polls)
	}
}

// The update that doesn't decode may come before the good ones.
func TestPollingKeepsTheHighestOffset(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)
	calls := 0
	early := strings.Replace(badUpdate, "10009", "9999", 1)
	bot.RespondWith("getUpdates", func(telegrambottest.Call) (any, error) {
		if calls++; calls == 1 {
			return pollUpdates(early, startUpdate), nil
		}
		return []any{}, nil
	})

	result := client.Command("telegram:poll --once -v").AssertSuccessful().AssertErrorOutputContains("Handled 1 updates.")

	if polls := bot.Calls("getUpdates"); len(polls) != 2 || polls[1].String("offset") != "10001" {
		t.Fatalf("polls = %+v", polls)
	}
	if skipped, handled := strings.Index(result.Stderr, "update 9999"), strings.Index(result.Stderr, "Update 10000"); skipped < 0 || handled < skipped {
		t.Fatalf("the updates weren't taken in order:\n%s", result.Stderr)
	}
}

// An update whose ID can't be read either doesn't move the offset.
func TestPollingWithAnUnreadableUpdateID(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)
	bot.Respond("getUpdates", pollUpdates(`{"update_id":"x"}`))

	client.Command("telegram:poll --once").AssertSuccessful().AssertErrorOutputContains("Handled 0 updates.")

	client.AssertReported(telegrambot.ErrBadUpdate)
	bot.AssertSentTimes("getUpdates", 1)
}

// Without allowed updates, the webhook and polling send an empty list,
// which Telegram reads as its default, instead of keeping an old filter.
func TestNoAllowedUpdatesResetsTelegramsFilter(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)

	client.Command("telegram:webhook --setup").AssertSuccessful()
	client.Command("telegram:poll --once").AssertSuccessful()

	bot.AssertSent("setWebhook", func(c telegrambottest.Call) bool { return c.String("allowed_updates") == "[]" })
	bot.AssertSent("getUpdates", func(c telegrambottest.Call) bool { return c.String("allowed_updates") == "[]" })
}

func TestNoAllowedUpdatesResetsTheFilterWithACertificateToo(t *testing.T) {
	cert := filepath.Join(t.TempDir(), "cert.pem")
	if err := os.WriteFile(cert, []byte("CERT"), 0o600); err != nil {
		t.Fatal(err)
	}
	client := newAppWith(t, env(map[string]string{"TELEGRAM_CERTIFICATE_PATH": cert}))
	bot := fake(t, client)

	client.Command("telegram:webhook --setup").AssertSuccessful()

	bot.AssertSent("setWebhook", func(c telegrambottest.Call) bool { return len(c.Files) == 1 && c.String("allowed_updates") == "[]" })
}

// slowServer answers after delay, or when the request gives up.
func slowServer(t *testing.T, delay time.Duration) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true,"result":{"message_id":1,"date":1,"chat":{"id":1,"type":"private"}}}`))
	}))
	t.Cleanup(server.Close)

	return server
}

func appWithHTTPTimeout(t *testing.T, server *httptest.Server, timeout time.Duration, configure ...func(cfg *telegrambot.Config)) *laraveltest.Client {
	t.Helper()

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{telegrambot.New(configure...)},
		HTTP:     func(c *httpclient.Client) *httpclient.Client { return c.Timeout(timeout) },
	}, env(map[string]string{"TELEGRAM_API_BASE_URL": server.URL}))
}

// An upload takes longer than a plain call, so it gets a timeout of its own.
func TestUploadsOutlastTheHTTPTimeout(t *testing.T) {
	server := slowServer(t, 400*time.Millisecond)
	client := appWithHTTPTimeout(t, server, 100*time.Millisecond)
	main := telegrambot.From(client.Context()).Default()

	if _, err := main.SendDocument(client.Context(), telegrambot.Params{"chat_id": 1, "document": telegrambot.FileData([]byte("PDF"), "a.pdf")}); err != nil {
		t.Fatalf("the upload failed: %v", err)
	}
	if _, err := main.SendDocument(client.Context(), telegrambot.Params{"chat_id": 1, "document": telegrambot.FileID("AgAD")}); err == nil {
		t.Fatal("a call without an upload outlasted the application's timeout")
	}
	if got := telegrambot.From(client.Context()).Config().UploadTimeout; got != 5*time.Minute || telegrambot.DefaultUploadTimeout != 5*time.Minute {
		t.Fatalf("UploadTimeout = %s", got)
	}
}

func TestTheUploadTimeoutIsConfigurable(t *testing.T) {
	server := slowServer(t, 400*time.Millisecond)
	client := appWithHTTPTimeout(t, server, time.Minute, func(cfg *telegrambot.Config) { cfg.UploadTimeout = 100 * time.Millisecond })
	main := telegrambot.From(client.Context()).Default()

	_, err := main.SendDocument(client.Context(), telegrambot.Params{"chat_id": 1, "document": telegrambot.FileData([]byte("PDF"), "a.pdf")})
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("err = %v", err)
	}
}

// Listing the default bot in TELEGRAM_BOTS keeps its configuration.
func TestTheDefaultBotMayBeListedInTelegramBots(t *testing.T) {
	client := newAppWith(t, env(map[string]string{"TELEGRAM_BOTS": "main, support"}))
	cfg := telegrambot.From(client.Context()).Config()

	if len(cfg.Bots) != 2 || cfg.Bots["main"].Token != token || cfg.Bots["main"].Username != "AcmeBot" || cfg.Bots["support"].Token != supportToken {
		t.Fatalf("bots = %+v", cfg.Bots)
	}

	// Its own variables still win when they are set.
	client = newAppWith(t, env(map[string]string{"TELEGRAM_BOTS": "main,support", "TELEGRAM_MAIN_BOT_TOKEN": "555:main_token"}))
	if got := telegrambot.From(client.Context()).Config().Bots["main"]; got.Token != "555:main_token" || got.Username != "" {
		t.Fatalf("main = %+v", got)
	}
}

const businessUpdate = `{"update_id":10011,"business_message":{"message_id":5,"business_connection_id":"bc-1","from":{"id":1111111,"is_bot":false,"first_name":"Test"},"chat":{"id":1111111,"first_name":"Test","type":"private"},"date":1,"text":"Do you deliver?"}}`

// A reply to a business message goes out on behalf of the business account.
func TestRepliesToBusinessMessagesKeepTheConnection(t *testing.T) {
	answer := func(c *telegrambot.Context) error {
		_, err := c.Reply("Yes")
		return err
	}
	client := newApp(t, withHandlers(telegrambot.On("business_message", answer), telegrambot.OnMessage(answer)))
	bot := fake(t, client)

	post(client, "main", businessUpdate).AssertOK()
	post(client, "main", textUpdate).AssertOK()

	calls := bot.Calls("sendMessage")
	if len(calls) != 2 || calls[0].String("business_connection_id") != "bc-1" || calls[1].Params["business_connection_id"] != nil {
		t.Fatalf("calls = %+v", calls)
	}
	update, _ := telegrambot.ParseUpdate([]byte(businessUpdate))
	if update.BusinessMessage.BusinessConnectionID != "bc-1" {
		t.Fatalf("message = %+v", update.BusinessMessage)
	}
}

// A local Bot API server in --local mode gives an absolute path on its own
// disk, which isn't served over HTTP.
func TestDownloadingALocalServersFileFails(t *testing.T) {
	client := newApp(t)
	bot := fake(t, client)
	main := telegrambot.From(client.Context()).Default()

	_, err := main.DownloadFile(client.Context(), "/var/lib/telegram-bot-api/"+token+"/documents/file_1.pdf")

	if !errors.Is(err, telegrambot.ErrLocalFile) || strings.Contains(err.Error(), token) || !strings.Contains(err.Error(), "/var/lib/telegram-bot-api/<token>/documents/file_1.pdf") {
		t.Fatalf("err = %v", err)
	}
	bot.AssertNothingSent()
}

// A test that fakes another HTTP API with httpclienttest still gets the Bot
// API calls in telegrambottest's fake.
func TestAnotherAPIsFakeLeavesTheBotAPIToTheTelegramFake(t *testing.T) {
	weather := telegrambot.NewCommand("weather", "The forecast", func(c *telegrambot.Context) error {
		res, err := httpclient.Get(c, "https://api.weather.example/forecast")
		if err != nil {
			return err
		}
		_, err = c.Reply(res.Text())
		return err
	})
	client := newApp(t, withCommands(weather))
	bot := fake(t, client).File("photos/file_1.jpg", []byte("JPEG"))
	api := httpclienttest.New(client).Respond("api.weather.example/*", httpclienttest.Text("Sunny")).PreventStrayRequests()

	post(client, "main", privateCommand("/weather", 8)).AssertOK().AssertNothingReported()

	bot.AssertReplied("Sunny")
	data, err := telegrambot.From(client.Context()).Default().DownloadFile(client.Context(), "photos/file_1.jpg")
	if err != nil || string(data) != "JPEG" {
		t.Fatalf("data = %q, err = %v", data, err)
	}
	api.AssertSentCount(1)
}

// With telegrambottest's fake, a relative path still uploads from the
// application's base path.
func TestTheFakeUploadsFromTheBasePath(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "chart.png"), []byte("PNG"), 0o600); err != nil {
		t.Fatal(err)
	}
	client := laraveltest.New(t, laravel.Options{
		Packages:  []laravel.Package{telegrambot.New()},
		Configure: func(cfg *config.Config, _ *config.Env) { cfg.App.BasePath = base },
	}, env(nil))
	bot := fake(t, client)

	_, err := telegrambot.From(client.Context()).Default().SendPhoto(client.Context(), telegrambot.Params{"chat_id": 1, "photo": telegrambot.FilePath("chart.png")})
	if err != nil {
		t.Fatal(err)
	}
	bot.AssertSent("sendPhoto", func(c telegrambottest.Call) bool { return len(c.Files) == 1 && string(c.Files[0].Contents) == "PNG" })
}
