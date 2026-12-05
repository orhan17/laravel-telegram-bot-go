package telegrambot

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/httpclient"

	"github.com/orhan17/laravel-telegram-bot-go/internal/testhook"
)

// Bot is one of the configured bots. Get one with [Telegram.Bot].
type Bot struct {
	name     string
	cfg      BotConfig
	tg       *Telegram
	commands *commandSet
	handlers []Handler
	err      error
}

// Name returns the bot's name in the configuration.
func (b *Bot) Name() string { return b.name }

// Username returns the bot's username from the configuration, without the @.
func (b *Bot) Username() string { return b.cfg.Username }

// WebhookSecret returns the secret token Telegram sends with each update:
// the configured one, or the one derived from the token. Tests post updates
// with it.
func (b *Bot) WebhookSecret() string { return b.cfg.WebhookSecret }

// Params are the parameters of a Bot API method, as in Telegram's
// documentation. Values are encoded as JSON; an [InputFile] that holds a
// path or data is uploaded, also inside lists such as a media group's.
type Params map[string]any

var methodPattern = regexp.MustCompile(`^[A-Za-z]{1,64}$`)

// Call calls any Bot API method with params and decodes its result into T:
//
//	ok, err := bot.Call[bool](ctx, "setChatTitle", telegrambot.Params{"chat_id": id, "title": "News"})
//
// A failure Telegram reports is an [*Error].
func (b *Bot) Call[T any](ctx context.Context, method string, params Params) (T, error) {
	var zero T
	result, err := b.call(ctx, method, params)
	if err != nil {
		return zero, err
	}

	var out T
	if err := json.Unmarshal(result, &out); err != nil {
		return zero, fmt.Errorf("telegram: the %s result doesn't decode: %w", method, err)
	}

	return out, nil
}

// call sends a Bot API request and returns its result.
//
// The Bot API takes the token in the URL path, which the HTTP client writes
// to debug logs, traces and error messages. So the request goes to
// /bot/{method} and tokenTransport adds the token to a copy of the request on
// its way out.
func (b *Bot) call(ctx context.Context, method string, params Params) (jsontext.Value, error) {
	if b.err != nil {
		return nil, b.err
	}
	if !methodPattern.MatchString(method) {
		return nil, fmt.Errorf("telegram: %q isn't a Bot API method", method)
	}
	build, uploads, err := encode(params)
	if err != nil {
		return nil, fmt.Errorf("telegram: the %s parameters don't encode: %w", method, err)
	}
	// An upload may take much longer than the HTTP client's timeout, and
	// one cut short may still have posted the message.
	if uploads {
		build = withTimeout(build, b.tg.cfg.UploadTimeout)
	}
	if wait := pollTimeout(method, params); wait > 0 {
		build = withTimeout(build, wait+15*time.Second)
	}

	ctx = b.context(ctx)
	endpoint := b.tg.cfg.BaseURL + "/bot/" + method
	for attempt := 1; ; attempt++ {
		res, err := build(b.client()).Post(ctx, endpoint)
		// An application whose HTTP client ensures success gets the Bot
		// API's answer as a StatusError. Read it the same way.
		if status, ok := errors.AsType[*httpclient.StatusError](err); ok && status.Response != nil {
			res, err = status.Response, nil
		}
		if err != nil {
			return nil, b.redact(err)
		}

		result, failure := decode(b.name, method, res)
		if failure == nil {
			return result, nil
		}

		// Telegram asks to wait when the bot sends too fast. Wait once,
		// if it isn't long, and leave longer waits to the caller. A wait
		// past ctx's deadline, such as the webhook's, would only end in
		// ctx's error, so the caller gets Telegram's at once.
		wait := time.Duration(failure.RetryAfter) * time.Second
		if failure.Code != http.StatusTooManyRequests || attempt > 1 || wait <= 0 || wait > b.tg.cfg.MaxRetryAfter {
			return nil, failure
		}
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < wait {
			return nil, failure
		}

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// client returns the HTTP client that sends the bot's calls: the
// application's, or while a test's fake of the Bot API is installed, the
// package's own, which an httpclienttest fake of the application's other
// HTTP APIs doesn't wrap.
func (b *Bot) client() *httpclient.Client {
	if b.tg.fake.Load() != nil {
		return b.tg.faked
	}

	return httpclient.Transport(b.tg.transport)
}

// context returns ctx with the bot's token for tokenTransport and its name
// for a fake.
func (b *Bot) context(ctx context.Context) context.Context {
	return testhook.WithBot(context.WithValue(ctx, tokenKey{}, b.cfg.Token), b.name)
}

// redact returns err with the bot's token left out of its text.
func (b *Bot) redact(err error) error {
	if err == nil || !strings.Contains(err.Error(), b.cfg.Token) {
		return err
	}

	return redactedError{err, b.cfg.Token}
}

// pollTimeout returns the long polling timeout of a getUpdates call, which
// the HTTP client's timeout has to outlast.
func pollTimeout(method string, params Params) time.Duration {
	if method != "getUpdates" {
		return 0
	}
	seconds, _ := strconv.Atoi(fmt.Sprint(params["timeout"]))

	return time.Duration(seconds) * time.Second
}

func withTimeout(build func(c *httpclient.Client) *httpclient.Client, timeout time.Duration) func(c *httpclient.Client) *httpclient.Client {
	return func(c *httpclient.Client) *httpclient.Client {
		return build(c).Timeout(timeout)
	}
}

// decode returns the result of a Bot API response, or the error it reports.
func decode(bot, method string, res *httpclient.Response) (jsontext.Value, *Error) {
	var answer struct {
		OK          bool           `json:"ok"`
		Result      jsontext.Value `json:"result"`
		ErrorCode   int            `json:"error_code"`
		Description string         `json:"description"`
		Parameters  struct {
			RetryAfter      int   `json:"retry_after"`
			MigrateToChatID int64 `json:"migrate_to_chat_id"`
		} `json:"parameters"`
	}

	// The result is only kept here, and decoded strictly later. Invalid
	// UTF-8 or a duplicate name in one of many updates mustn't fail the
	// others.
	if err := json.Unmarshal(res.Body, &answer, lenient...); err != nil {
		if res.Successful() {
			return nil, &Error{Bot: bot, Method: method, Code: res.Status, Description: "the response is not JSON"}
		}

		return nil, &Error{Bot: bot, Method: method, Code: res.Status, Description: http.StatusText(res.Status)}
	}

	if answer.OK && res.Successful() {
		return answer.Result, nil
	}

	return nil, &Error{
		Bot:             bot,
		Method:          method,
		Code:            cmp.Or(answer.ErrorCode, res.Status),
		Description:     answer.Description,
		RetryAfter:      answer.Parameters.RetryAfter,
		MigrateToChatID: answer.Parameters.MigrateToChatID,
	}
}

// Error is an error the Bot API reported.
type Error struct {
	Bot         string
	Method      string
	Code        int
	Description string
	// RetryAfter is how many seconds Telegram asked to wait, after a 429.
	RetryAfter int
	// MigrateToChatID is the new ID of a group that became a supergroup.
	MigrateToChatID int64
}

func (e *Error) Error() string {
	return fmt.Sprintf("telegram: %s of the %s bot failed with %d: %s", e.Method, e.Bot, e.Code, e.Description)
}

// Blocked reports whether the user blocked the bot or deleted their account.
func (e *Error) Blocked() bool {
	return e.Code == http.StatusForbidden
}

// Permanent reports whether calling again can't help, such as when a chat
// doesn't exist (400) or the bot was blocked (403).
func (e *Error) Permanent() bool {
	return httpclient.PermanentStatus(e.Code)
}

// tokenKey carries the bot token of one request to tokenTransport.
type tokenKey struct{}

// transport sends Bot API requests to a test's fake when one is installed,
// and to Telegram otherwise.
type transport struct {
	tg   *Telegram
	next http.RoundTripper
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if fake := t.tg.fake.Load(); fake != nil {
		return (*fake).RoundTrip(req)
	}

	return t.next.RoundTrip(req)
}

// tokenTransport puts the bot token into the path of a copy of each request,
// so the URL that the HTTP client logs and traces never holds it. The
// response points back at the request without the token, since the HTTP
// client reports its URL in errors and hands it to AfterResponse hooks.
type tokenTransport struct {
	next http.RoundTripper
}

func (t tokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, _ := req.Context().Value(tokenKey{}).(string)
	if token == "" {
		return t.next.RoundTrip(req)
	}

	out := req
	if strings.Contains(req.URL.Path, "/bot/") {
		out = req.Clone(req.Context())
		out.URL.Path = strings.Replace(out.URL.Path, "/bot/", "/bot"+token+"/", 1)
		out.URL.RawPath = ""
	}

	res, err := t.next.RoundTrip(out)
	if res != nil {
		res.Request = withoutToken(req, token)
	}
	if err != nil {
		return res, redactedError{err, token}
	}

	return res, nil
}

// withoutToken returns req, or a copy of it without the token when a
// redirect put the token into its path.
func withoutToken(req *http.Request, token string) *http.Request {
	if !strings.Contains(req.URL.Path, token) {
		return req
	}
	out := req.Clone(req.Context())
	out.URL.Path = strings.ReplaceAll(out.URL.Path, token, "")
	out.URL.RawPath = ""

	return out
}

// redactedError is an error whose text leaves the token out.
type redactedError struct {
	err   error
	token string
}

func (e redactedError) Error() string { return strings.ReplaceAll(e.err.Error(), e.token, "<token>") }
func (e redactedError) Unwrap() error { return e.err }

// encode returns a function that gives the client the request body: JSON,
// or a multipart form when params upload files, and whether they do.
func encode(params Params) (func(c *httpclient.Client) *httpclient.Client, bool, error) {
	var uploads []upload
	body := make(map[string]any, len(params))
	for _, key := range sortedKeys(params) {
		value := params[key]
		if file, ok := asFile(value); ok && file.uploads() {
			if err := file.check(); err != nil {
				return nil, false, fmt.Errorf("%s: %w", key, err)
			}
			uploads = append(uploads, upload{field: key, file: file})
			continue
		}
		replaced, err := attachments(value, &uploads)
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", key, err)
		}
		body[key] = replaced
	}

	if len(uploads) == 0 {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, false, err
		}

		return func(c *httpclient.Client) *httpclient.Client {
			return c.Body(encoded, "application/json")
		}, false, nil
	}

	form := url.Values{}
	for key, value := range body {
		if text, ok := value.(string); ok {
			form.Set(key, text)
			continue
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", key, err)
		}
		form.Set(key, string(encoded))
	}

	return func(c *httpclient.Client) *httpclient.Client {
		c = c.Form(form)
		for _, u := range uploads {
			c = c.Attach(u.field, u.file.attachment())
		}

		return c
	}, true, nil
}

type upload struct {
	field string
	file  InputFile
}

// attachments returns value with each file that uploads, at any depth of
// maps and lists, replaced by an attach:// reference to a part of its own.
func attachments(value any, uploads *[]upload) (any, error) {
	if file, ok := asFile(value); ok {
		if err := file.check(); err != nil {
			return nil, err
		}
		if !file.uploads() {
			return file.reference(), nil
		}
		field := "file" + strconv.Itoa(len(*uploads))
		*uploads = append(*uploads, upload{field: field, file: file})

		return "attach://" + field, nil
	}

	switch v := value.(type) {
	case Params:
		return attachments(map[string]any(v), uploads)
	case map[string]any:
		out := make(map[string]any, len(v))
		for _, key := range sortedKeys(v) {
			replaced, err := attachments(v[key], uploads)
			if err != nil {
				return nil, err
			}
			out[key] = replaced
		}
		return out, nil
	case []Params:
		out := make([]any, len(v))
		for i, item := range v {
			replaced, err := attachments(item, uploads)
			if err != nil {
				return nil, err
			}
			out[i] = replaced
		}
		return out, nil
	case []map[string]any:
		out := make([]any, len(v))
		for i, item := range v {
			replaced, err := attachments(item, uploads)
			if err != nil {
				return nil, err
			}
			out[i] = replaced
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			replaced, err := attachments(item, uploads)
			if err != nil {
				return nil, err
			}
			out[i] = replaced
		}
		return out, nil
	}

	return value, nil
}

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
