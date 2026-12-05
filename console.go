package telegrambot

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/urls"
)

var botArgument = []laravel.Argument{{Name: "BOT", Description: "The bot's name in the configuration, the default bot unless given"}}

// pick returns the bot named in args, every bot with all, or the default.
func (t *Telegram) pick(args []string, all bool) ([]*Bot, error) {
	if all && len(args) > 0 {
		return nil, console.Usagef("give a bot or --all, not both")
	}
	if len(t.bots) == 0 {
		return nil, errors.New("no bots are configured: set TELEGRAM_BOT_TOKEN")
	}
	if all {
		bots := make([]*Bot, 0, len(t.bots))
		for _, name := range t.Bots() {
			bots = append(bots, t.bots[name])
		}
		return bots, nil
	}

	name := ""
	if len(args) > 0 {
		name = args[0]
	}
	bot := t.Bot(name)
	if bot.err != nil {
		return nil, fmt.Errorf("no bot is configured as %q: the bots are %s", bot.name, strings.Join(t.Bots(), ", "))
	}

	return []*Bot{bot}, nil
}

// redactText returns text without the bot's token, for output.
func (b *Bot) redactText(text string) string {
	return strings.ReplaceAll(text, b.cfg.Token, "<token>")
}

// webhookCommand is telegram:webhook, which sets, removes or shows the
// webhook of a bot.
type webhookCommand struct {
	tg                               *Telegram
	setup, remove, info, all, dropIt bool
}

func (*webhookCommand) Name() string { return "telegram:webhook" }
func (*webhookCommand) Description() string {
	return "Set up, remove or show a bot's webhook on Telegram's servers"
}
func (*webhookCommand) Arguments() []laravel.Argument { return botArgument }

func (w *webhookCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&w.setup, "setup", false, "Give Telegram the webhook URL, secret and settings")
	flags.BoolVar(&w.remove, "remove", false, "Remove the webhook, to poll for updates instead")
	flags.BoolVar(&w.info, "info", false, "Show the webhook's state, the default")
	flags.BoolVar(&w.all, "all", false, "Act on every configured bot")
	flags.BoolVar(&w.dropIt, "drop-pending-updates", false, "Drop the updates waiting for the bot, with --setup or --remove")
}

func (w *webhookCommand) Run(ctx context.Context, c *console.Console) error {
	bots, err := w.tg.pick(c.Args, w.all)
	if err != nil {
		return err
	}
	if w.setup && w.remove {
		return console.Usagef("give --setup or --remove, not both")
	}

	for _, bot := range bots {
		switch {
		case w.setup:
			err = w.setUp(ctx, c, bot)
		case w.remove:
			_, err = bot.DeleteWebhook(ctx, w.dropIt)
			if err == nil {
				c.Successf("Removed the webhook of the %s bot.", bot.name)
			}
		}
		if err == nil && (w.info || !w.setup && !w.remove) {
			err = showWebhook(ctx, c, bot)
		}
		if err != nil {
			return err
		}
	}

	return nil
}

func (w *webhookCommand) setUp(ctx context.Context, c *console.Console, bot *Bot) error {
	address, err := bot.WebhookURL(ctx)
	if err != nil {
		return err
	}
	if parsed, err := url.Parse(address); err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return fmt.Errorf("telegram needs an HTTPS webhook URL, and the %s bot's is %s: set APP_URL or TELEGRAM_WEBHOOK_URL", bot.name, bot.redactText(address))
	}

	params := Params{"url": address, "secret_token": bot.cfg.WebhookSecret}
	if bot.cfg.Certificate != "" {
		params["certificate"] = FilePath(bot.cfg.Certificate)
	}
	params["allowed_updates"] = allowedUpdates(bot)
	if bot.cfg.MaxConnections > 0 {
		params["max_connections"] = bot.cfg.MaxConnections
	}
	if w.dropIt {
		params["drop_pending_updates"] = true
	}
	if _, err := bot.SetWebhook(ctx, params); err != nil {
		return err
	}
	c.Successf("Set the webhook of the %s bot to %s.", bot.name, bot.redactText(address))

	return nil
}

// WebhookURL returns the URL that telegram:webhook --setup gives Telegram:
// the configured one, or the webhook route under APP_URL.
func (b *Bot) WebhookURL(ctx context.Context) (string, error) {
	if b.err != nil {
		return "", b.err
	}
	if b.cfg.WebhookURL != "" {
		return b.cfg.WebhookURL, nil
	}

	return urls.Route(ctx, "telegram.webhook", "bot", b.name)
}

func showWebhook(ctx context.Context, c *console.Console, bot *Bot) error {
	info, err := bot.GetWebhookInfo(ctx)
	if err != nil {
		return err
	}

	address := info.URL
	if address == "" {
		address = "none, the bot polls"
	}
	lastError := "none"
	if info.LastErrorDate != 0 {
		lastError = time.Unix(info.LastErrorDate, 0).UTC().Format(time.DateTime) + " UTC: " + info.LastErrorMessage
	}
	allowed := "Telegram's default"
	if len(info.AllowedUpdates) > 0 {
		allowed = strings.Join(info.AllowedUpdates, ", ")
	}
	rows := [][]string{
		{"URL", address},
		{"Pending updates", strconv.Itoa(info.PendingUpdateCount)},
		{"Last error", lastError},
		{"Max connections", strconv.Itoa(info.MaxConnections)},
		{"IP address", info.IPAddress},
		{"Allowed updates", allowed},
		{"Custom certificate", strconv.FormatBool(info.HasCustomCertificate)},
	}
	for _, row := range rows {
		row[1] = bot.redactText(row[1])
	}
	c.Linef("The webhook of the %s bot:", bot.name)
	c.Table([]string{"Setting", "Value"}, rows)

	return nil
}

// pollCommand is telegram:poll, which handles a bot's updates by long
// polling, for development without a public URL.
type pollCommand struct {
	tg      *Telegram
	timeout int
	limit   int
	once    bool
}

func (*pollCommand) Name() string { return "telegram:poll" }
func (*pollCommand) Description() string {
	return "Handle a bot's updates by long polling, for local development"
}
func (*pollCommand) Arguments() []laravel.Argument { return botArgument }
func (*pollCommand) LongRunning() bool             { return true }

func (p *pollCommand) Flags(flags *flag.FlagSet) {
	flags.IntVar(&p.timeout, "timeout", 30, "How many `seconds` each request waits for updates")
	flags.IntVar(&p.limit, "limit", 100, "The most updates to get at once, from 1 to 100")
	flags.BoolVar(&p.once, "once", false, "Handle the waiting updates, then stop")
}

func (p *pollCommand) Run(ctx context.Context, c *console.Console) error {
	bots, err := p.tg.pick(c.Args, false)
	if err != nil {
		return err
	}
	bot := bots[0]
	if p.timeout < 0 || p.limit < 1 || p.limit > 100 {
		return console.Usagef("--timeout can't be negative, and --limit is 1 to 100")
	}

	params := Params{"timeout": p.timeout, "limit": p.limit}
	if p.once {
		params["timeout"] = 0
	} else {
		c.Infof("Polling the %s bot for updates. Press Ctrl+C to stop.", bot.name)
	}
	params["allowed_updates"] = allowedUpdates(bot)

	var offset, requested int64
	handled := 0
	delay := time.Second
	for ctx.Err() == nil {
		if offset != 0 {
			params["offset"] = offset
		}
		requested = offset
		updates, err := bot.GetUpdates(ctx, params)
		bad := badUpdates(err)
		if err != nil && len(bad) == 0 {
			if ctx.Err() != nil {
				break
			}
			if failure, ok := errors.AsType[*Error](err); ok && failure.Code == http.StatusConflict {
				return fmt.Errorf("%w: run telegram:webhook --remove to poll instead", err)
			}
			if failure, ok := errors.AsType[*Error](err); p.once || ok && failure.Permanent() {
				return err
			}
			c.Warnf("Getting updates failed, trying again in %s: %v", delay, err)
			select {
			case <-ctx.Done():
			case <-time.After(delay):
			}
			delay = min(delay*2, 30*time.Second)
			continue
		}
		delay = time.Second

		// Handle the updates in order, and move past the ones that don't
		// decode, so that Telegram doesn't send them again and again.
		for _, item := range inOrder(updates, bad) {
			if ctx.Err() != nil {
				break
			}
			if item.bad != nil {
				c.Warnf("Skipped an update: %v", item.bad)
				laravel.Report(ctx, item.bad)
				if item.id == 0 {
					// Its ID didn't decode either: there is nothing to
					// move past.
					continue
				}
			} else {
				c.Verbosef("Update %d: %s", item.id, item.update.Type())
				bot.HandleUpdate(ctx, item.update)
				handled++
			}
			offset = item.id + 1
		}
		if p.once {
			break
		}
	}

	if offset != requested {
		// Telegram forgets the handled updates on the next request
		// that starts after them, so send one before stopping.
		confirm, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if _, err := bot.GetUpdates(confirm, Params{"offset": offset, "limit": 1, "timeout": 0}); err != nil {
			c.Warnf("Telegram may send the last updates again: %v", err)
		}
	}
	if p.once {
		c.Successf("Handled %d updates.", handled)
	}

	return nil
}

// allowedUpdates returns the allowed_updates parameter of a bot. An empty
// list stands for Telegram's default; leaving the parameter out would keep
// the list Telegram was given last.
func allowedUpdates(bot *Bot) []string {
	if len(bot.cfg.AllowedUpdates) == 0 {
		return []string{}
	}

	return bot.cfg.AllowedUpdates
}

// badUpdates returns the updates that GetUpdates left out, if err is about
// them alone.
func badUpdates(err error) []*BadUpdateError {
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return nil
	}
	var bad []*BadUpdateError
	for _, err := range joined.Unwrap() {
		failure, ok := err.(*BadUpdateError)
		if !ok {
			return nil
		}
		bad = append(bad, failure)
	}

	return bad
}

// polled is an update of a getUpdates batch, or one that doesn't decode.
type polled struct {
	id     int64
	update *Update
	bad    *BadUpdateError
}

// inOrder returns the updates and the bad ones in the order of their IDs.
func inOrder(updates []*Update, bad []*BadUpdateError) []polled {
	items := make([]polled, 0, len(updates)+len(bad))
	for _, update := range updates {
		items = append(items, polled{id: update.UpdateID, update: update})
	}
	for _, failure := range bad {
		items = append(items, polled{id: failure.UpdateID, bad: failure})
	}
	slices.SortStableFunc(items, func(a, b polled) int { return cmp.Compare(a.id, b.id) })

	return items
}

// commandsCommand is telegram:commands, which puts the bots' commands in
// Telegram's menu.
type commandsCommand struct {
	tg       *Telegram
	all      bool
	remove   bool
	scope    string
	language string
}

func (*commandsCommand) Name() string { return "telegram:commands" }
func (*commandsCommand) Description() string {
	return "Put a bot's commands in Telegram's command menu"
}
func (*commandsCommand) Arguments() []laravel.Argument { return botArgument }

func (m *commandsCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&m.all, "all", false, "Act on every configured bot")
	flags.BoolVar(&m.remove, "delete", false, "Remove the commands from the menu")
	flags.StringVar(&m.scope, "scope", "", "Who sees the menu: default, all_private_chats, all_group_chats or all_chat_administrators")
	flags.StringVar(&m.language, "language", "", "A two-letter language `code` the menu is for")
}

var scopes = []string{"default", "all_private_chats", "all_group_chats", "all_chat_administrators"}

func (m *commandsCommand) Run(ctx context.Context, c *console.Console) error {
	bots, err := m.tg.pick(c.Args, m.all)
	if err != nil {
		return err
	}
	if m.scope != "" && !slices.Contains(scopes, m.scope) {
		return console.Usagef("--scope is one of %s", strings.Join(scopes, ", "))
	}
	params := Params{}
	if m.scope != "" {
		params["scope"] = Params{"type": m.scope}
	}
	if m.language != "" {
		params["language_code"] = m.language
	}

	for _, bot := range bots {
		if m.remove {
			if _, err := bot.DeleteMyCommands(ctx, params); err != nil {
				return err
			}
			c.Successf("Removed the commands of the %s bot from the menu.", bot.name)
			continue
		}

		menu := bot.MenuCommands()
		if _, err := bot.SetMyCommands(ctx, menu, params); err != nil {
			return err
		}
		for _, command := range menu {
			c.Linef("/%s - %s", command.Command, command.Description)
		}
		c.Successf("Put %d commands of the %s bot in the menu.", len(menu), bot.name)
	}

	return nil
}
