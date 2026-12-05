// Package telegrambottest fakes the Bot API in tests of an application that
// uses telegrambot, and posts updates to its webhook:
//
//	func TestStartGreets(t *testing.T) {
//		client := tests.New(t)
//		bot := telegrambottest.New(t, client)
//
//		telegrambottest.PostUpdate(client, "", telegrambottest.TextUpdate(42, "/start")).AssertOK()
//
//		bot.AssertReplied("Welcome!")
//	}
//
// The fake answers every Bot API method with a plausible result unless told
// otherwise, records each call, and never reaches Telegram. While it is
// installed, Bot API calls skip the application's HTTP client and its
// fakes, so a test may fake other HTTP APIs with httpclienttest.
package telegrambottest

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode/utf16"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	telegrambot "github.com/orhan17/laravel-telegram-bot-go"
	"github.com/orhan17/laravel-telegram-bot-go/internal/testhook"
)

// Fake answers and records the Bot API calls of one application.
type Fake struct {
	t  testing.TB
	tg *telegrambot.Telegram

	mu      sync.Mutex
	answers map[string]func(call Call) (any, error)
	files   map[string][]byte
	calls   []Call
	nextID  int64
}

// Call is a recorded Bot API call.
type Call struct {
	// Bot is the name of the bot that called.
	Bot    string
	Method string
	// Params are the parameters as JSON decodes them, so numbers are
	// float64; String reads any of them as text.
	Params map[string]any
	// Files are the uploaded files.
	Files []File
}

// File is an uploaded file.
type File struct {
	Field    string
	Name     string
	Contents []byte
}

// String returns a parameter as text: a string as it is, a number without
// a fraction as an integer, and anything else as JSON.
func (c Call) String(key string) string {
	switch value := c.Params[key].(type) {
	case nil:
		return ""
	case string:
		return value
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	default:
		encoded, _ := json.Marshal(value, json.Deterministic(true))
		return string(encoded)
	}
}

// New installs a fake Bot API in the application that client tests. It fails
// the test when the application has a fake already.
func New(t testing.TB, client interface{ Context() context.Context }) *Fake {
	t.Helper()

	f := &Fake{t: t, tg: telegrambot.From(client.Context()), answers: map[string]func(Call) (any, error){}, files: map[string][]byte{}}
	if !testhook.Install(client.Context(), roundTripper(f.roundTrip)) {
		t.Fatal("telegrambottest: the application has a fake Bot API already")
	}

	return f
}

// Respond answers every call of method with result.
func (f *Fake) Respond(method string, result any) *Fake {
	return f.RespondWith(method, func(Call) (any, error) { return result, nil })
}

// RespondWith answers every call of method with what answer returns. An
// error answers as a failure: a *telegrambot.Error with its code,
// description and retry_after, and any other error as a 500.
func (f *Fake) RespondWith(method string, answer func(call Call) (any, error)) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[method] = answer

	return f
}

// Fail answers every call of method with a failure, such as 403 "Forbidden:
// bot was blocked by the user".
func (f *Fake) Fail(method string, code int, description string) *Fake {
	return f.RespondWith(method, func(Call) (any, error) {
		return nil, &telegrambot.Error{Code: code, Description: description}
	})
}

// File serves contents as the file at filePath for Bot.DownloadFile.
func (f *Fake) File(filePath string, contents []byte) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[filePath] = contents

	return f
}

// Calls returns the recorded calls of method, or every call for "".
func (f *Fake) Calls(method string) []Call {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.DeleteFunc(slices.Clone(f.calls), func(c Call) bool { return method != "" && c.Method != method })
}

// AssertSent fails the test unless method was called, and, with match,
// unless one of its calls matches.
func (f *Fake) AssertSent(method string, match ...func(call Call) bool) {
	f.t.Helper()
	if len(f.matching(method, match)) == 0 {
		f.t.Errorf("telegrambottest: no %s call matches; the calls were %s", method, f.describe())
	}
}

// AssertNotSent fails the test if method was called, or, with match, if one
// of its calls matches.
func (f *Fake) AssertNotSent(method string, match ...func(call Call) bool) {
	f.t.Helper()
	if found := f.matching(method, match); len(found) > 0 {
		f.t.Errorf("telegrambottest: got %d matching %s calls, want none; the calls were %s", len(found), method, f.describe())
	}
}

// AssertSentTimes fails the test unless method was called times times.
func (f *Fake) AssertSentTimes(method string, times int) {
	f.t.Helper()
	if got := len(f.Calls(method)); got != times {
		f.t.Errorf("telegrambottest: %s was called %d times, want %d; the calls were %s", method, got, times, f.describe())
	}
}

// AssertNothingSent fails the test if the application called the Bot API.
func (f *Fake) AssertNothingSent() {
	f.t.Helper()
	if calls := f.Calls(""); len(calls) > 0 {
		f.t.Errorf("telegrambottest: the application called the Bot API: %s", f.describe())
	}
}

// AssertReplied fails the test unless a bot sent a message with this text.
func (f *Fake) AssertReplied(text string) {
	f.t.Helper()
	f.AssertSent("sendMessage", func(c Call) bool { return c.String("text") == text })
}

func (f *Fake) matching(method string, match []func(Call) bool) []Call {
	return slices.DeleteFunc(f.Calls(method), func(c Call) bool {
		for _, m := range match {
			if !m(c) {
				return true
			}
		}
		return false
	})
}

func (f *Fake) describe() string {
	calls := f.Calls("")
	if len(calls) == 0 {
		return "none"
	}
	described := make([]string, len(calls))
	for i, c := range calls {
		params, _ := json.Marshal(c.Params, json.Deterministic(true))
		described[i] = fmt.Sprintf("%s %s %s", c.Bot, c.Method, params)
	}

	return strings.Join(described, "; ")
}

type roundTripper func(req *http.Request) (*http.Response, error)

func (rt roundTripper) RoundTrip(req *http.Request) (*http.Response, error) { return rt(req) }

func (f *Fake) roundTrip(req *http.Request) (*http.Response, error) {
	call := Call{Bot: testhook.Bot(req.Context()), Params: map[string]any{}}
	if filePath, ok := strings.CutPrefix(req.URL.Path, "/file/bot/"); ok {
		call.Method, call.Params["file_path"] = "downloadFile", filePath
		f.record(call)

		f.mu.Lock()
		contents, found := f.files[filePath]
		f.mu.Unlock()
		if !found {
			return respond(req, http.StatusNotFound, []byte("Not Found")), nil
		}
		return respond(req, http.StatusOK, contents), nil
	}

	_, call.Method, _ = strings.Cut(req.URL.Path, "/bot/")
	if err := read(req, &call); err != nil {
		return nil, err
	}
	f.record(call)

	f.mu.Lock()
	answer, ok := f.answers[call.Method]
	f.mu.Unlock()
	if !ok {
		answer = f.fallback
	}
	result, err := answer(call)
	if err != nil {
		failure, ok := errors.AsType[*telegrambot.Error](err)
		if !ok {
			failure = &telegrambot.Error{Code: http.StatusInternalServerError, Description: err.Error()}
		}
		body := map[string]any{"ok": false, "error_code": failure.Code, "description": failure.Description}
		if failure.RetryAfter > 0 {
			body["parameters"] = map[string]any{"retry_after": failure.RetryAfter}
		}
		encoded, _ := json.Marshal(body)
		return respond(req, failure.Code, encoded), nil
	}

	encoded, err := json.Marshal(map[string]any{"ok": true, "result": result})
	if err != nil {
		return nil, err
	}

	return respond(req, http.StatusOK, encoded), nil
}

func (f *Fake) record(call Call) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

// read decodes a request's JSON or multipart body into call.
func read(req *http.Request, call *Call) error {
	if req.Body == nil {
		return nil
	}
	defer req.Body.Close()

	mediaType, params, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if mediaType != "multipart/form-data" {
		body, err := io.ReadAll(req.Body)
		if err != nil || len(bytes.TrimSpace(body)) == 0 {
			return err
		}
		return json.Unmarshal(body, &call.Params)
	}

	form := multipart.NewReader(req.Body, params["boundary"])
	for {
		part, err := form.NextPart()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		contents, err := io.ReadAll(part)
		if err != nil {
			return err
		}
		if part.FileName() != "" {
			call.Files = append(call.Files, File{Field: part.FormName(), Name: part.FileName(), Contents: contents})
			continue
		}
		var decoded any
		if (bytes.HasPrefix(contents, []byte("{")) || bytes.HasPrefix(contents, []byte("["))) && json.Unmarshal(contents, &decoded) == nil {
			call.Params[part.FormName()] = decoded
		} else {
			call.Params[part.FormName()] = string(contents)
		}
	}
}

func respond(req *http.Request, status int, body []byte) *http.Response {
	return &http.Response{
		StatusCode:    status,
		Status:        strconv.Itoa(status) + " " + http.StatusText(status),
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        http.Header{"Content-Type": {"application/json"}},
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
	}
}

// fallback answers a method nobody told the fake about with a plausible
// result: a sent message, the bot itself, no updates, or true.
func (f *Fake) fallback(call Call) (any, error) {
	switch call.Method {
	case "getMe":
		bot := f.tg.Bot(call.Bot)
		return map[string]any{"id": 1, "is_bot": true, "first_name": bot.Name(), "username": bot.Username()}, nil
	case "getUpdates", "getMyCommands":
		return []any{}, nil
	case "getWebhookInfo":
		return map[string]any{"url": "", "has_custom_certificate": false, "pending_update_count": 0}, nil
	case "getFile":
		id := call.String("file_id")
		return map[string]any{"file_id": id, "file_unique_id": id, "file_path": "files/" + id}, nil
	case "getChat":
		return chat(call), nil
	case "copyMessage":
		return map[string]any{"message_id": f.id()}, nil
	case "sendMediaGroup":
		media, _ := call.Params["media"].([]any)
		messages := make([]any, len(media))
		for i := range media {
			messages[i] = f.message(call)
		}
		return messages, nil
	}

	inline := call.Params["inline_message_id"] != nil
	if strings.HasPrefix(call.Method, "send") && call.Method != "sendChatAction" || call.Method == "forwardMessage" ||
		strings.HasPrefix(call.Method, "editMessage") && !inline {
		return f.message(call), nil
	}

	return true, nil
}

func (f *Fake) id() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++

	return f.nextID
}

func (f *Fake) message(call Call) map[string]any {
	message := map[string]any{"message_id": f.id(), "date": 0, "chat": chat(call)}
	if id, ok := call.Params["message_id"].(float64); ok && strings.HasPrefix(call.Method, "editMessage") {
		message["message_id"] = id
	}
	for _, key := range []string{"text", "caption"} {
		if text := call.String(key); text != "" {
			message[key] = text
		}
	}

	return message
}

func chat(call Call) map[string]any {
	chat := map[string]any{"id": 0, "type": "private"}
	switch id := call.Params["chat_id"].(type) {
	case float64:
		chat["id"] = id
	case string:
		if n, err := strconv.ParseInt(id, 10, 64); err == nil {
			chat["id"] = n
		} else {
			chat["type"], chat["username"] = "channel", strings.TrimPrefix(id, "@")
		}
	}

	return chat
}

// PostUpdate posts update to the webhook of the bot with this name, or of
// the default bot for "", with the bot's secret, as Telegram does.
func PostUpdate(client *laraveltest.Client, bot string, update any) *webtest.Response {
	b := telegrambot.From(client.Context()).Bot(bot)

	return client.WithHeader(telegrambot.SecretHeader, b.WebhookSecret()).
		PostJSON(client.Route("telegram.webhook", "bot", b.Name()), update)
}

var updateIDs atomic.Int64

// TextUpdate returns an update with a text message from user 7 in the
// private chat chatID. Commands in the text, such as /start, are marked as
// Telegram marks them.
func TextUpdate(chatID int64, text string) *telegrambot.Update {
	return &telegrambot.Update{
		UpdateID: updateIDs.Add(1),
		Message: &telegrambot.Message{
			MessageID: updateIDs.Add(1),
			From:      &telegrambot.User{ID: 7, FirstName: "Taylor", Username: "taylor"},
			Chat:      telegrambot.Chat{ID: chatID, Type: "private", FirstName: "Taylor"},
			Date:      1767225600,
			Text:      text,
			Entities:  commandEntities(text),
		},
	}
}

// CallbackUpdate returns an update with a press of a button whose callback
// data is data, under a message in the private chat chatID.
func CallbackUpdate(chatID int64, data string) *telegrambot.Update {
	from := telegrambot.User{ID: 7, FirstName: "Taylor", Username: "taylor"}

	return &telegrambot.Update{
		UpdateID: updateIDs.Add(1),
		CallbackQuery: &telegrambot.CallbackQuery{
			ID:           strconv.FormatInt(updateIDs.Add(1), 10),
			From:         from,
			ChatInstance: "1",
			Data:         data,
			Message: &telegrambot.Message{
				MessageID: updateIDs.Add(1),
				Chat:      telegrambot.Chat{ID: chatID, Type: "private", FirstName: "Taylor"},
				Date:      1767225600,
				Text:      "Choose",
			},
		},
	}
}

// commandEntities marks each word that starts with a slash as a command,
// with offsets in UTF-16 code units.
func commandEntities(text string) []telegrambot.MessageEntity {
	var entities []telegrambot.MessageEntity
	offset := 0
	for _, word := range strings.SplitAfter(text, " ") {
		trimmed := strings.TrimRight(word, " ")
		if len(trimmed) > 1 && trimmed[0] == '/' {
			entities = append(entities, telegrambot.MessageEntity{Type: "bot_command", Offset: offset, Length: len(utf16.Encode([]rune(trimmed)))})
		}
		offset += len(utf16.Encode([]rune(word)))
	}

	return entities
}
