package telegrambot_test

import (
	"errors"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	telegrambot "github.com/orhan17/laravel-telegram-bot-go"
)

func startupError(vars map[string]string, configure ...func(cfg *telegrambot.Config)) error {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(vars),
		Packages: []laravel.Package{telegrambot.New(configure...)},
	})

	return err
}

var noop = func(*telegrambot.Context) error { return nil }

func TestABadConfigurationStopsTheApplication(t *testing.T) {
	valid := map[string]string{"TELEGRAM_BOT_TOKEN": token}
	withEnv := func(extra map[string]string) map[string]string {
		vars := map[string]string{"TELEGRAM_BOT_TOKEN": token}
		for k, v := range extra {
			vars[k] = v
		}
		return vars
	}
	commands := func(commands ...telegrambot.Command) func(cfg *telegrambot.Config) {
		return func(cfg *telegrambot.Config) { cfg.Commands = commands }
	}
	var nilCommand *telegrambot.FuncCommand

	for name, test := range map[string]struct {
		vars      map[string]string
		configure func(cfg *telegrambot.Config)
		want      string
	}{
		"bad token":            {map[string]string{"TELEGRAM_BOT_TOKEN": "AAH-not:a token"}, nil, "the token of the main bot doesn't look like a bot token"},
		"token without id":     {map[string]string{"TELEGRAM_BOT_TOKEN": "abc:def"}, nil, "doesn't look like a bot token"},
		"token with no id":     {map[string]string{"TELEGRAM_BOT_TOKEN": ":def"}, nil, "doesn't look like a bot token"},
		"listed without token": {withEnv(map[string]string{"TELEGRAM_BOTS": "news"}), nil, "the news bot has no token: set TELEGRAM_NEWS_BOT_TOKEN"},
		"default missing":      {map[string]string{"TELEGRAM_BOTS": "news", "TELEGRAM_NEWS_BOT_TOKEN": token}, nil, `the default bot "main" isn't configured`},
		"bad bot name":         {withEnv(map[string]string{"TELEGRAM_BOTS": "a/b", "TELEGRAM_A_B_BOT_TOKEN": token}), nil, `the bot name "a/b" may hold only`},
		"bad secret":           {withEnv(map[string]string{"TELEGRAM_WEBHOOK_SECRET": "has space"}), nil, "the webhook secret of the main bot"},
		"too many connections": {withEnv(map[string]string{"TELEGRAM_WEBHOOK_MAX_CONNECTIONS": "101"}), nil, "takes 1 to 100 connections, not 101"},
		"negative connections": {valid, func(cfg *telegrambot.Config) {
			bot := cfg.Bots["main"]
			bot.MaxConnections = -1
			cfg.Bots["main"] = bot
		}, "not -1"},
		"webhook path":         {withEnv(map[string]string{"TELEGRAM_WEBHOOK_PATH": "/telegram/webhook"}), nil, "hold a {bot} segment"},
		"relative path":        {withEnv(map[string]string{"TELEGRAM_WEBHOOK_PATH": "telegram/{bot}"}), nil, "needs to start with /"},
		"command name":         {valid, commands(telegrambot.NewCommand("Start", "x", noop)), `the command name "Start" may hold only`},
		"long command name":    {valid, commands(telegrambot.NewCommand(strings.Repeat("a", 33), "x", noop)), "may hold only 1 to 32"},
		"alias name":           {valid, commands(telegrambot.NewCommand("start", "x", noop).WithAliases("go-go")), `"go-go"`},
		"two commands":         {valid, commands(telegrambot.NewCommand("start", "x", noop), telegrambot.NewCommand("start", "y", noop)), "has two /start commands"},
		"alias clash":          {valid, commands(telegrambot.NewCommand("start", "x", noop), telegrambot.NewCommand("go", "y", noop).WithAliases("start")), "/start names both the start and the go command"},
		"help alias clash":     {valid, commands(telegrambot.NewCommand("listcommands", "x", noop)), "/listcommands names both"},
		"no description":       {valid, commands(telegrambot.NewCommand("start", "", noop)), "needs a description of 1 to 256 characters"},
		"long description":     {valid, commands(telegrambot.NewCommand("start", strings.Repeat("é", 257), noop)), "needs a description"},
		"nil command":          {valid, commands(nil), "has a nil command"},
		"nil pointer command":  {valid, commands(nilCommand), "panicked while it was registered"},
		"pattern text":         {valid, commands(telegrambot.NewCommand("start", "x", noop).WithPattern("name")), "has text outside {placeholders}"},
		"pattern unclosed":     {valid, commands(telegrambot.NewCommand("start", "x", noop).WithPattern("{name")), "has an unclosed {"},
		"pattern name":         {valid, commands(telegrambot.NewCommand("start", "x", noop).WithPattern("{1st}")), `"1st" isn't an argument name`},
		"pattern twice":        {valid, commands(telegrambot.NewCommand("start", "x", noop).WithPattern("{a} {a}")), `the argument "a" appears twice`},
		"pattern regexp":       {valid, commands(telegrambot.NewCommand("start", "x", noop).WithPattern("{a: (}")), "missing closing )"},
		"handler type":         {valid, func(cfg *telegrambot.Config) { cfg.Handlers = []telegrambot.Handler{telegrambot.On("Message", noop)} }, `"Message" isn't an update type`},
		"handler without func": {valid, func(cfg *telegrambot.Config) { cfg.Handlers = []telegrambot.Handler{telegrambot.On("message", nil)} }, "the message handler has no function"},
		"bot handler type": {valid, func(cfg *telegrambot.Config) {
			bot := cfg.Bots["main"]
			bot.Handlers = []telegrambot.Handler{telegrambot.On("message.", noop)}
			cfg.Bots["main"] = bot
		}, "the handlers of the main bot"},
	} {
		t.Run(name, func(t *testing.T) {
			configure := []func(cfg *telegrambot.Config){}
			if test.configure != nil {
				configure = append(configure, test.configure)
			}
			err := startupError(test.vars, configure...)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("err = %v, want %q", err, test.want)
			}
			if strings.Contains(err.Error(), "AAH-not") || strings.Contains(err.Error(), token) {
				t.Fatalf("the error holds the token: %v", err)
			}
		})
	}
}

func TestPatternsMayHoldBraces(t *testing.T) {
	code := telegrambot.NewCommand("code", "Enter a code", func(c *telegrambot.Context) error {
		_, err := c.Reply(c.Arg("code") + "|" + c.Arg("rest"))
		return err
	}).WithPattern(`{ code : \d{3} }{rest}`)
	client := newApp(t, withCommands(code))
	bot := fake(t, client)

	post(client, "main", privateCommand("/code 123 more", 5)).AssertOK()
	post(client, "main", privateCommand("/code 12 more", 5)).AssertOK()

	if got := replies(bot); len(got) != 2 || got[0] != "123|more" || got[1] != "|" {
		t.Fatalf("replies = %q", got)
	}
}

func TestWithoutBotsTheApplicationStillStarts(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{telegrambot.New()}})
	tg := telegrambot.From(client.Context())

	if _, err := tg.Default().GetMe(client.Context()); !errors.Is(err, telegrambot.ErrUnknownBot) {
		t.Fatalf("err = %v", err)
	}
	if len(tg.Bots()) != 0 || tg.Default().Commands() != nil || tg.Default().MenuCommands() != nil {
		t.Fatalf("bots = %v", tg.Bots())
	}
	client.WithHeader(telegrambot.SecretHeader, "x").PostBody("/telegram/main/webhook", "application/json", []byte(startUpdate)).AssertNotFound()
	client.Command("telegram:webhook").AssertFailed().AssertErrorOutputContains("no bots are configured: set TELEGRAM_BOT_TOKEN")
}

func TestABotsOwnCommandReplacesASharedOne(t *testing.T) {
	client := newApp(t, withCommands(start, greet), func(cfg *telegrambot.Config) {
		main := cfg.Bots["main"]
		main.Commands = []telegrambot.Command{telegrambot.NewCommand("start", "Start here", func(c *telegrambot.Context) error {
			_, err := c.Reply("Own start")
			return err
		})}
		cfg.Bots["main"] = main
	})
	bot := fake(t, client)

	post(client, "main", startUpdate).AssertOK()
	post(client, "support", startUpdate).AssertOK()

	if got := replies(bot); len(got) != 2 || got[0] != "Own start" || got[1] != "Welcome, Test!" {
		t.Fatalf("replies = %q", got)
	}
	menu := telegrambot.From(client.Context()).Bot("main").MenuCommands()
	if len(menu) != 3 || menu[0].Command != "start" || menu[0].Description != "Start here" || menu[1].Command != "greet" || menu[2].Command != "help" {
		t.Fatalf("menu = %+v", menu)
	}
}

func TestAConfiguredUsernameLosesItsAt(t *testing.T) {
	client := newApp(t, withCommands(start), func(cfg *telegrambot.Config) {
		main := cfg.Bots["main"]
		main.Username = "@AcmeBot"
		cfg.Bots["main"] = main
	})
	bot := fake(t, client)

	post(client, "main", groupCommand("/start@AcmeBot", 14)).AssertOK()

	bot.AssertSentTimes("sendMessage", 1)
	if got := telegrambot.From(client.Context()).Default().Username(); got != "AcmeBot" {
		t.Fatalf("username = %q", got)
	}
}

func TestTheConfigurationComesFromTheEnvironment(t *testing.T) {
	client := newAppWith(t, env(map[string]string{
		"TELEGRAM_DEFAULT_BOT":                       "acme",
		"TELEGRAM_BOTS":                              "support, news-feed",
		"TELEGRAM_NEWS_FEED_BOT_TOKEN":               "555:news_token",
		"TELEGRAM_NEWS_FEED_WEBHOOK_URL":             "https://news.example.com/hook",
		"TELEGRAM_NEWS_FEED_ALLOWED_UPDATES":         "channel_post, callback_query",
		"TELEGRAM_NEWS_FEED_CERTIFICATE_PATH":        "storage/cert.pem",
		"TELEGRAM_NEWS_FEED_WEBHOOK_MAX_CONNECTIONS": "5",
		"TELEGRAM_API_BASE_URL":                      "http://localhost:8081/",
		"TELEGRAM_WEBHOOK_PATH":                      "/hooks/{bot}",
	}))
	cfg := telegrambot.From(client.Context()).Config()

	if cfg.Default != "acme" || cfg.BaseURL != "http://localhost:8081" || cfg.WebhookPath != "/hooks/{bot}" || len(cfg.Bots) != 3 {
		t.Fatalf("cfg = %+v", cfg)
	}
	news := cfg.Bots["news-feed"]
	if news.Token != "555:news_token" || news.WebhookURL != "https://news.example.com/hook" || news.Certificate != "storage/cert.pem" ||
		news.MaxConnections != 5 || strings.Join(news.AllowedUpdates, ",") != "channel_post,callback_query" {
		t.Fatalf("news = %+v", news)
	}
	if cfg.Bots["acme"].Token != token || cfg.Bots["acme"].Username != "AcmeBot" {
		t.Fatalf("acme = %+v", cfg.Bots["acme"])
	}
	if got := client.Route("telegram.webhook", "bot", "acme"); got != "https://bot.example.com/hooks/acme" {
		t.Fatalf("route = %s", got)
	}
}
