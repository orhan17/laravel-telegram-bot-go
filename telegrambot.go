// Package telegrambot builds Telegram bots in Laravel Go. It is a port of
// irazasyed/telegram-bot-sdk: several bots from the configuration, a webhook
// route that turns Telegram's requests into typed updates, commands such as
// /start and /help, handlers by update type, an event for every update, and a
// client for the Bot API.
package telegrambot

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclient"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/orhan17/laravel-telegram-bot-go/internal/testhook"
)

// DefaultBaseURL is the Bot API server. A local Bot API server has its own.
const DefaultBaseURL = "https://api.telegram.org"

// DefaultWebhookPath is where Telegram posts the updates of each bot.
const DefaultWebhookPath = "/telegram/{bot}/webhook"

// SecretHeader is the header in which Telegram sends a webhook's secret token.
const SecretHeader = "X-Telegram-Bot-Api-Secret-Token"

// DefaultWebhookTimeout is how long the webhook route may take to answer
// unless [Config.WebhookTimeout] says otherwise.
const DefaultWebhookTimeout = 30 * time.Second

// DefaultUploadTimeout is how long a Bot API call that uploads files may
// take unless [Config.UploadTimeout] says otherwise.
const DefaultUploadTimeout = 5 * time.Minute

// Config is the package's configuration. Register fills it from the
// environment, then applies the functions passed to [New].
type Config struct {
	// Default is the name of the bot used when none is named.
	// TELEGRAM_DEFAULT_BOT sets it, and it is "main" unless set.
	Default string
	// Bots are the bots by name. TELEGRAM_BOT_TOKEN and the variables next
	// to it add the default bot; TELEGRAM_BOTS lists more of them, and may
	// list the default bot too.
	Bots map[string]BotConfig
	// BaseURL is the Bot API server. TELEGRAM_API_BASE_URL sets it.
	BaseURL string
	// WebhookPath is the path of the webhook route, with a {bot} segment
	// for the bot's name. TELEGRAM_WEBHOOK_PATH sets it.
	WebhookPath string
	// MaxRetryAfter is the longest wait the client accepts when Telegram
	// answers 429 Too Many Requests. It waits once and tries again; a
	// longer wait fails the call, and so does a wait that would end after
	// the context's deadline, such as the webhook's.
	MaxRetryAfter time.Duration
	// WebhookTimeout is how long the webhook route may take to answer
	// before it answers 503, which makes Telegram send the update again.
	// Commands and handlers run with a deadline a tenth earlier, so calls
	// that take their context end in time. Zero means
	// [DefaultWebhookTimeout], and a negative value removes the timeout.
	WebhookTimeout time.Duration
	// UploadTimeout is how long a Bot API call that uploads files may
	// take, in place of the HTTP client's timeout. Zero means
	// [DefaultUploadTimeout].
	UploadTimeout time.Duration
	// Commands are the commands of every bot. A bot's own command with the
	// same name replaces one of these.
	Commands []Command
	// Handlers run for the updates of every bot, before the bot's own.
	Handlers []Handler
	// WithoutHelp leaves out the generated /help command.
	WithoutHelp bool
}

// BotConfig is the configuration of one bot.
type BotConfig struct {
	// Token is the bot's token from @BotFather.
	Token string
	// Username is the bot's username, without the @. With it, commands
	// addressed to another bot, such as /start@OtherBot, are ignored.
	Username string
	// WebhookURL is the URL that telegram:webhook --setup gives Telegram.
	// It defaults to the webhook route under APP_URL.
	WebhookURL string
	// WebhookSecret is the secret token Telegram sends with each update.
	// Without one, the package derives a secret from the token.
	WebhookSecret string
	// Certificate is the path of a self-signed public key certificate to
	// upload with the webhook.
	Certificate string
	// AllowedUpdates are the update types Telegram sends to the webhook
	// and to telegram:poll, such as "message" and "callback_query". Empty
	// means Telegram's default, every type but a few: the commands send an
	// empty list, which also clears a list Telegram was given before.
	AllowedUpdates []string
	// MaxConnections is how many connections Telegram may open to the
	// webhook at once, from 1 to 100. Zero leaves Telegram's default, 40.
	MaxConnections int
	// Commands are the bot's own commands.
	Commands []Command
	// Handlers are the bot's own update handlers.
	Handlers []Handler
}

// Telegram is the package and its service. Install it with
// laravel.Options.Packages and reach it with [From].
type Telegram struct {
	configure []func(cfg *Config)
	cfg       Config
	bots      map[string]*Bot
	transport http.RoundTripper
	fake      atomic.Pointer[http.RoundTripper]
	// faked sends the Bot API calls while a test's fake is installed.
	faked *httpclient.Client
}

// New returns the package. Each configure function changes the settings that
// Register read from the environment.
func New(configure ...func(cfg *Config)) *Telegram {
	return &Telegram{configure: configure}
}

// Register reads the configuration, checks it, and registers the webhook
// route, the console commands and the service.
func (t *Telegram) Register(app *laravel.Registrar) error {
	cfg := fromEnv(app.Env())
	for _, configure := range t.configure {
		configure(&cfg)
	}
	cfg.BaseURL = strings.TrimRight(cmp.Or(cfg.BaseURL, DefaultBaseURL), "/")
	cfg.WebhookPath = cmp.Or(cfg.WebhookPath, DefaultWebhookPath)
	cfg.Default = cmp.Or(cfg.Default, "main")
	cfg.WebhookTimeout = cmp.Or(cfg.WebhookTimeout, DefaultWebhookTimeout)
	cfg.UploadTimeout = cmp.Or(cfg.UploadTimeout, DefaultUploadTimeout)

	if !strings.Contains(cfg.WebhookPath, "{bot}") || !strings.HasPrefix(cfg.WebhookPath, "/") {
		return fmt.Errorf("telegram: the webhook path %q needs to start with / and hold a {bot} segment", cfg.WebhookPath)
	}
	if err := checkHandlers(cfg.Handlers, "Config.Handlers"); err != nil {
		return err
	}

	bots := make(map[string]*Bot, len(cfg.Bots))
	for _, name := range slices.Sorted(maps.Keys(cfg.Bots)) {
		bot, err := t.newBot(name, cfg.Bots[name], &cfg)
		if err != nil {
			return err
		}
		bots[name] = bot
	}
	if _, ok := bots[cfg.Default]; !ok && len(bots) > 0 {
		return fmt.Errorf("telegram: the default bot %q isn't configured: set TELEGRAM_BOT_TOKEN, or TELEGRAM_DEFAULT_BOT to one of %s", cfg.Default, strings.Join(slices.Sorted(maps.Keys(bots)), ", "))
	}

	t.cfg = cfg
	t.bots = bots
	t.transport = &transport{tg: t, next: tokenTransport{next: defaultTransport()}}
	// A test's fake of the Bot API answers through a client of its own, so
	// that an httpclienttest fake of the application's other HTTP APIs
	// doesn't answer the Bot API calls first.
	t.faked = httpclient.New(httpclient.Options{BasePath: app.Config().App.BasePath}).Transport(t.transport)

	app.Services(t)
	app.Bare(func(route *routing.Router, _ *config.Config) {
		route.Post(cfg.WebhookPath, t.webhook).
			Name("telegram.webhook").
			Timeout(cfg.WebhookTimeout).
			Middleware(verifySecret{tg: t}).
			Limits(web.Limits{Fields: web.NoLimit})
	})
	app.Commands(&webhookCommand{tg: t}, &pollCommand{tg: t}, &commandsCommand{tg: t})

	return nil
}

var _ laravel.Package = (*Telegram)(nil)

// fromEnv reads the settings from the environment. The default bot comes
// from TELEGRAM_BOT_TOKEN and its neighbours, and each name in TELEGRAM_BOTS
// from the same variables with the name after TELEGRAM_, such as
// TELEGRAM_SUPPORT_BOT_TOKEN. The default bot may be listed too: it keeps
// the settings of TELEGRAM_BOT_TOKEN unless its own token variable is set.
func fromEnv(env *config.Env) Config {
	cfg := Config{
		Default:       env.String("TELEGRAM_DEFAULT_BOT", "main"),
		BaseURL:       env.String("TELEGRAM_API_BASE_URL", DefaultBaseURL),
		WebhookPath:   env.String("TELEGRAM_WEBHOOK_PATH", DefaultWebhookPath),
		MaxRetryAfter: time.Minute,
		Bots:          map[string]BotConfig{},
	}

	read := func(prefix string) (BotConfig, bool) {
		token, ok := env.Lookup(prefix + "BOT_TOKEN")
		return BotConfig{
			Token:          token,
			Username:       strings.TrimPrefix(env.String(prefix+"BOT_USERNAME", ""), "@"),
			WebhookURL:     env.String(prefix+"WEBHOOK_URL", ""),
			WebhookSecret:  env.String(prefix+"WEBHOOK_SECRET", ""),
			Certificate:    env.String(prefix+"CERTIFICATE_PATH", ""),
			AllowedUpdates: env.List(prefix + "ALLOWED_UPDATES"),
			MaxConnections: env.Int(prefix+"WEBHOOK_MAX_CONNECTIONS", 0),
		}, ok
	}

	if bot, ok := read("TELEGRAM_"); ok {
		cfg.Bots[cfg.Default] = bot
	}
	for _, name := range env.List("TELEGRAM_BOTS") {
		bot, ok := read("TELEGRAM_" + envName(name) + "_")
		if _, read := cfg.Bots[name]; read && !ok {
			continue
		}
		cfg.Bots[name] = bot
	}

	return cfg
}

// envName is a bot's name as it appears in variable names: upper case, with
// anything but letters and digits as underscores.
func envName(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		}
		return '_'
	}, name)
}

var (
	botNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	tokenPattern   = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)
	secretPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
)

func (t *Telegram) newBot(name string, cfg BotConfig, all *Config) (*Bot, error) {
	if !botNamePattern.MatchString(name) {
		return nil, fmt.Errorf("telegram: the bot name %q may hold only letters, digits, _ and -", name)
	}
	if cfg.Token == "" {
		return nil, fmt.Errorf("telegram: the %s bot has no token: set TELEGRAM_%s_BOT_TOKEN", name, envName(name))
	}
	// The error leaves the token out, since startup errors reach logs.
	if !tokenPattern.MatchString(cfg.Token) {
		return nil, fmt.Errorf("telegram: the token of the %s bot doesn't look like a bot token, which is the bot's ID, a colon and a secret", name)
	}
	if cfg.WebhookSecret == "" {
		cfg.WebhookSecret = deriveSecret(cfg.Token)
	} else if !secretPattern.MatchString(cfg.WebhookSecret) {
		return nil, fmt.Errorf("telegram: the webhook secret of the %s bot may hold only 1 to 256 letters, digits, _ and -", name)
	}
	if cfg.MaxConnections < 0 || cfg.MaxConnections > 100 {
		return nil, fmt.Errorf("telegram: the webhook of the %s bot takes 1 to 100 connections, not %d", name, cfg.MaxConnections)
	}
	cfg.Username = strings.TrimPrefix(cfg.Username, "@")
	if err := checkHandlers(cfg.Handlers, "the handlers of the "+name+" bot"); err != nil {
		return nil, err
	}

	bot := &Bot{name: name, cfg: cfg, tg: t, handlers: slices.Concat(all.Handlers, cfg.Handlers)}
	commands, err := newCommandSet(bot, all.Commands, cfg.Commands, !all.WithoutHelp)
	if err != nil {
		return nil, err
	}
	bot.commands = commands

	return bot, nil
}

// deriveSecret returns the webhook secret of a bot that has none set: an
// HMAC of a fixed text keyed by the token, which reveals nothing about it.
func deriveSecret(token string) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("laravel-telegram-bot-go webhook secret"))

	return hex.EncodeToString(mac.Sum(nil))
}

// From returns the package that ctx's application installed. It panics when
// the application didn't list the package.
func From(ctx context.Context) *Telegram {
	return laravel.ServicesOf[*Telegram](ctx)
}

// Bot returns the bot with this name, or the default bot for "". A bot that
// isn't configured fails each call with an error that wraps [ErrUnknownBot].
func (t *Telegram) Bot(name string) *Bot {
	name = cmp.Or(name, t.cfg.Default)
	if bot, ok := t.bots[name]; ok {
		return bot
	}

	return &Bot{name: name, tg: t, err: fmt.Errorf("%w: %q", ErrUnknownBot, name)}
}

// Default returns the default bot.
func (t *Telegram) Default() *Bot {
	return t.Bot("")
}

// Bots returns the names of the configured bots, sorted.
func (t *Telegram) Bots() []string {
	return slices.Sorted(maps.Keys(t.bots))
}

// Config returns the configuration the package registered with.
func (t *Telegram) Config() Config {
	return t.cfg
}

// ErrUnknownBot is the error of a bot that isn't configured.
var ErrUnknownBot = errors.New("telegram: no bot is configured with this name")

func init() {
	testhook.Install = func(ctx context.Context, rt http.RoundTripper) bool {
		return From(ctx).fake.CompareAndSwap(nil, &rt)
	}
}

// defaultTransport returns a copy of http.DefaultTransport, which a program
// may have replaced with a RoundTripper of its own.
func defaultTransport() http.RoundTripper {
	if transport, ok := http.DefaultTransport.(*http.Transport); ok {
		return transport.Clone()
	}

	return http.DefaultTransport
}
