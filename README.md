# Telegram bots for Laravel Go

A port of [irazasyed/telegram-bot-sdk](https://github.com/irazasyed/telegram-bot-sdk) and its Laravel integration to [Laravel Go](https://laravel.com/go): build Telegram bots that answer commands and updates.

- Several bots from the environment, with a default one
- A webhook route that checks Telegram's secret token in constant time and turns each request into a typed `Update`
- Commands such as `/start` and `/help`, with aliases, arguments (`{name} {age: \d+}`) and the bot's username suffix (`/start@AcmeBot`), and a generated `/help`
- Handlers by update type (`message`, `message.photo`, `message.successful_payment`, `callback_query`, `inline_query` and so on) and an `UpdateReceived` event for every update
- Replies from inside a command: `c.Reply`, `c.ReplyWithPhoto`, `c.ReplyWithChatAction`, `c.AnswerCallbackQuery`, `c.TriggerCommand`
- `telegram:webhook`, `telegram:poll` and `telegram:commands` console commands
- A Bot API client with typed methods, uploads, `Call` for any method and one wait on `429 Too Many Requests`
- A test fake with assertions on the methods your bot called
- The bot token never appears in logs, traces, errors, reports or command output

> **Status:** early release (`v0.x`). The API may change before `v1.0.0`; breaking changes will be listed in the release notes.

## Installation

```shell
go get github.com/orhan17/laravel-telegram-bot-go
```

List the package in `bootstrap/app.go` with your commands and handlers:

```go
import telegrambot "github.com/orhan17/laravel-telegram-bot-go"

Packages: []laravel.Package{
	telegrambot.New(func(cfg *telegrambot.Config) {
		cfg.Commands = []telegrambot.Command{bot.Start, bot.Weather}
		cfg.Handlers = []telegrambot.Handler{telegrambot.OnCallbackQuery(bot.Button)}
	}),
},
```

Create a bot with [@BotFather](https://t.me/BotFather) and set its token and username:

```env
TELEGRAM_BOT_TOKEN=123456789:AAH...
TELEGRAM_BOT_USERNAME=AcmeBot
```

Then point Telegram at your application. It needs `APP_URL` to be a public HTTPS address:

```shell
laravel telegram:webhook --setup
laravel telegram:commands
```

On your machine, without a public URL, poll instead: `laravel telegram:poll`.

## Usage

### Commands

A command is any type with `Name`, `Description` and `Handle`, or a function wrapped by `telegrambot.NewCommand`:

```go
var Start = telegrambot.NewCommand("start", "Start using the bot", func(c *telegrambot.Context) error {
	_, err := c.Reply("Welcome, " + c.From().FirstName + "!")
	return err
})
```

`c` is a `context.Context` too, so queries, events and jobs work with it as with a request. Here `weather.Forecast` stands for your own code:

```go
var Weather = telegrambot.NewCommand("weather", "The forecast for a city", func(c *telegrambot.Context) error {
	city, ok := c.Args["city"]
	if !ok {
		_, err := c.Reply("Usage: /weather Baku 3")
		return err
	}
	days, _ := strconv.Atoi(c.Args["days"])
	forecast, err := weather.Forecast(c, city, max(days, 1))
	if err != nil {
		return err
	}
	_, err = c.Reply(forecast)
	return err
}).WithPattern(`{city} {days: \d+}`).WithAliases("forecast")
```

- **Arguments:** `c.Arguments` is the text after the command, up to the next command in the message. A pattern names its parts: `{name}` is a word, and `{name: regexp}` matches the expression. Each argument ends at a space or the end of the text, so `{mode: on|off}` doesn't match `onward`, and patterns ignore case, as in the PHP SDK (`(?-i:...)` makes a part case-sensitive). `c.Args` holds the arguments that matched; a missing one is absent, and so are those after it.
- **Usernames:** in groups, users address a bot as `/start@AcmeBot`. With `TELEGRAM_BOT_USERNAME` set, commands addressed to other bots are ignored.
- **Help:** the package adds `/help` (alias `/listcommands`), which lists every command with its description. An unknown command runs it in a private chat, or when it names the bot. Add your own `help` command to replace it, or set `cfg.WithoutHelp`.
- **Hidden commands:** a command with a `Hidden() bool` method that returns true (`NewCommand(...).Hide()`) runs, but stays out of `/help` and the menu.
- **One command from another:** `c.TriggerCommand("help")`.
- **The menu:** `laravel telegram:commands` sends the commands to Telegram with `setMyCommands`, so the app shows them when a user types `/`. `--scope all_private_chats` and `--language en` narrow it; `--delete` removes them.

A type of your own works the same way, and may add `Aliases() []string`, `Pattern() string` and `Hidden() bool`:

```go
type Subscribe struct{}

func (Subscribe) Name() string        { return "subscribe" }
func (Subscribe) Description() string { return "Get the daily digest" }

func (Subscribe) Handle(c *telegrambot.Context) error {
	if err := db.Table("subscribers").Insert(c, db.Values{"chat_id": c.Chat().ID}); err != nil {
		return err
	}
	_, err := c.Reply("Subscribed.")
	return err
}
```

### Handlers

Handlers run for updates of one type: `"message"`, `"edited_message"`, `"channel_post"`, `"callback_query"`, `"inline_query"`, `"my_chat_member"` and every other field of Telegram's `Update`; a message type after a dot, such as `"message.photo"` or `"message.location"`; or `"*"` for every update.

The message types are those of the PHP SDK, which `Message.Type()` returns: `text`, `audio`, `animation`, `dice`, `document`, `game`, `photo`, `sticker`, `video`, `video_note`, `voice`, `contact`, `location`, `venue`, `poll`, `new_chat_members`, `left_chat_member`, `new_chat_title`, `new_chat_photo`, `delete_chat_photo`, `group_chat_created`, `supergroup_chat_created`, `channel_chat_created`, `migrate_to_chat_id`, `migrate_from_chat_id`, `pinned_message`, `invoice`, `successful_payment`, `passport_data`, `proximity_alert_triggered`, `video_chat_started`, `video_chat_ended`, `video_chat_participants_invited` and `web_app_data`. The PHP SDK's older names work too: `new_chat_member` runs with `new_chat_members`, and `voice_chat_started` and the other voice chat events with the video chat events Telegram renamed them to. Any other message type would never run, so the application refuses to start with it.

```go
telegrambot.OnCallbackQuery(func(c *telegrambot.Context) error {
	id, _ := strings.CutPrefix(c.Update.CallbackQuery.Data, "delete:")
	if err := files.Delete(c, id); err != nil {
		return err
	}
	return c.AnswerCallbackQuery(telegrambot.Params{"text": "Deleted"})
})

telegrambot.On("message.photo", func(c *telegrambot.Context) error {
	photo := c.Message().Photo
	file, err := c.Bot.GetFile(c, photo[len(photo)-1].FileID)
	if err != nil {
		return err
	}
	data, err := c.Bot.DownloadFile(c, file.FilePath)
	if err != nil {
		return err
	}
	return albums.Save(c, c.Chat().ID, data)
})
```

A message that ran a command doesn't run the `message` handlers. Commands run only for new messages, not for edited ones or channel posts.

For each update, the package dispatches the `telegrambot.UpdateReceived` event, then runs the message's commands, then the handlers. A listener, command or handler that returns an error or panics is reported with `laravel.Report` as a `*telegrambot.HandlerError` and doesn't stop the others. The webhook answers `200 OK` all the same, because Telegram sends an update again and again until it gets one.

The webhook route has a timeout, `cfg.WebhookTimeout`, 30 seconds unless set (a negative value removes it). Past it, the route answers `503`, and Telegram sends the update again, so a command that already wrote to the database runs a second time. To answer in time, commands and handlers run with a context whose deadline is a tenth earlier: Bot API calls and queries that take `c` end there, and a `429 Too Many Requests` wait that wouldn't fit fails the call at once instead of waiting. Still, queue slow work, and for commands with side effects, such as `Subscribe` above, skip a `c.Update.UpdateID` you have handled already.

### Replies

Inside a command or a handler, replies go to the update's chat, and into the same forum topic:

```go
c.Reply("Pick one", telegrambot.Params{"reply_markup": telegrambot.InlineKeyboard{
	{telegrambot.CallbackButton("Yes", "yes"), telegrambot.CallbackButton("No", "no")},
	{telegrambot.URLButton("Docs", "https://example.com/docs")},
}})
c.ReplyWithPhoto(telegrambot.FilePath("storage/app/chart.png"), telegrambot.Params{"caption": "This week"})
c.ReplyWithChatAction("typing")
c.ReplyWith("sendLocation", telegrambot.Params{"latitude": 40.4093, "longitude": 49.8671})
```

`telegrambot.ReplyKeyboard`, `telegrambot.RemoveKeyboard` and `telegrambot.ForceReply` are the other `reply_markup` values.

A reply to a business message, from a business account the bot manages, takes its `business_connection_id`, so it goes out on behalf of the business account.

### Several bots

The default bot comes from `TELEGRAM_BOT_TOKEN`, named `main` unless `TELEGRAM_DEFAULT_BOT` names it otherwise. List more in `TELEGRAM_BOTS`, and give each the same variables with its name after `TELEGRAM_`:

```env
TELEGRAM_BOTS=support
TELEGRAM_SUPPORT_BOT_TOKEN=987654321:BBB...
TELEGRAM_SUPPORT_BOT_USERNAME=AcmeSupportBot
```

Each bot has its webhook at `/telegram/{bot}/webhook`. `cfg.Commands` and `cfg.Handlers` serve every bot; a bot's own go in `cfg.Bots[name]`, and its command replaces a shared one with the same name:

```go
telegrambot.New(func(cfg *telegrambot.Config) {
	cfg.Commands = []telegrambot.Command{bot.Start}

	support := cfg.Bots["support"]
	support.Commands = []telegrambot.Command{bot.Ticket}
	cfg.Bots["support"] = support
})
```

Listing the default bot in `TELEGRAM_BOTS` too, as in `TELEGRAM_BOTS=main,support`, keeps the settings of `TELEGRAM_BOT_TOKEN` and its neighbours, unless `TELEGRAM_MAIN_BOT_TOKEN` is set.

Pass `--all` to the console commands to act on every bot, or the bot's name: `laravel telegram:webhook support --setup`.

### The Bot API

Reach a bot anywhere a context is, and call the Bot API with the parameters of Telegram's documentation:

```go
bot := telegrambot.From(ctx).Bot("support") // or .Default()

message, err := bot.SendMessage(ctx, telegrambot.Params{"chat_id": chatID, "text": "Your ticket is closed."})
ok, err := bot.Call[bool](ctx, "setChatTitle", telegrambot.Params{"chat_id": chatID, "title": "Acme"})
```

Typed methods cover the common ones: `GetMe`, `SendMessage`, `SendPhoto` and the other senders, `SendMediaGroup`, `EditMessageText`, `DeleteMessage`, `AnswerCallbackQuery`, `AnswerInlineQuery`, `GetFile`, `DownloadFile`, `SetMyCommands`, `GetUpdates`, `SetWebhook`, `DeleteWebhook`, `GetWebhookInfo` and more. `Call` reaches the rest.

Files go in `Params` as `telegrambot.FilePath(path)`, `FileData(bytes, name)`, `FileURL(url)` or `FileID(id)`. Files that upload are sent as a multipart form, also inside a media group's list, with a timeout of their own in place of the HTTP client's: `cfg.UploadTimeout`, 5 minutes unless set:

```go
bot.SendMediaGroup(ctx, telegrambot.Params{"chat_id": chatID, "media": []telegrambot.Params{
	{"type": "photo", "media": telegrambot.FilePath("storage/app/before.jpg")},
	{"type": "photo", "media": telegrambot.FilePath("storage/app/after.jpg")},
}})
```

A failure Telegram reports is a `*telegrambot.Error` with its code and description. `err.Blocked()` tells a user who blocked the bot, `err.MigrateToChatID` the new ID of a group that became a supergroup. When Telegram answers `429 Too Many Requests` with a wait of up to a minute (`cfg.MaxRetryAfter`), the client waits once and tries again, unless the wait would end after the context's deadline, as in the webhook.

`DownloadFile` reads the whole file into memory. A local Bot API server started with `--local` answers `getFile` with a path on its own disk, which it doesn't serve, so `DownloadFile` fails with `telegrambot.ErrLocalFile`: read the file from that path, on a disk the application shares with the server.

`GetUpdates` leaves out an update that doesn't decode and returns the others, with an error that joins a `*telegrambot.BadUpdateError` for each one left out. `telegram:poll` reports those and moves past them.

For updates you receive another way, such as from a queue, decode them with `telegrambot.ParseUpdate` and run them with `bot.HandleUpdate(ctx, update)`.

### The webhook

`telegram:webhook --setup` gives Telegram the webhook URL, `APP_URL` plus `/telegram/{bot}/webhook` unless `TELEGRAM_WEBHOOK_URL` sets another, with a secret token and the allowed updates. Telegram sends the secret in the `X-Telegram-Bot-Api-Secret-Token` header, and the route refuses any request without it with `403` before reading the body. Without `TELEGRAM_WEBHOOK_SECRET`, the secret is derived from the token, so it needs no setting and changes with the token. `--drop-pending-updates` drops the updates waiting for the bot.

`telegram:webhook` shows the webhook's state, with Telegram's last error. `--remove` removes it, which `telegram:poll` needs.

The route is outside the web group, so it needs no CSRF exception.

## Testing

`telegrambottest` fakes the Bot API, and `PostUpdate` posts an update to a bot's webhook with its secret, as Telegram does:

```go
func TestStartGreets(t *testing.T) {
	client := tests.New(t)
	bot := telegrambottest.New(t, client)

	telegrambottest.PostUpdate(client, "", telegrambottest.TextUpdate(42, "/start")).AssertOK()

	bot.AssertReplied("Welcome, Taylor!")
	bot.AssertSent("sendMessage", func(c telegrambottest.Call) bool {
		return c.String("chat_id") == "42"
	})
}
```

The fake answers every method with a plausible result (a sent message, `true`, no updates), unless `Respond`, `RespondWith` or `Fail` tells it otherwise, and records each call with its bot, parameters and files. `AssertSent`, `AssertNotSent`, `AssertSentTimes`, `AssertNothingSent` and `Calls` check them. `TextUpdate` and `CallbackUpdate` build updates; for others, post Telegram's JSON with `PostUpdate`.

While the fake is installed, Bot API calls skip the application's HTTP client and its fakes, so a test can fake another API with `httpclienttest`, such as the weather service of `/weather`, and still find the replies in the Telegram fake. Without it, Bot API calls go through the application's HTTP client, and an `httpclienttest` fake sees them as requests to `api.telegram.org/bot/...`, without the token.

The package's own tests run with `go test -race ./...`.

## Configuration

| Variable | Default | Description |
| --- | --- | --- |
| `TELEGRAM_BOT_TOKEN` | | The default bot's token from @BotFather |
| `TELEGRAM_BOT_USERNAME` | | The default bot's username, to ignore commands for other bots |
| `TELEGRAM_DEFAULT_BOT` | `main` | The default bot's name |
| `TELEGRAM_BOTS` | | Other bots' names, separated by commas |
| `TELEGRAM_WEBHOOK_URL` | `APP_URL` + the route | The URL `telegram:webhook --setup` gives Telegram |
| `TELEGRAM_WEBHOOK_SECRET` | derived from the token | The secret token Telegram sends with each update |
| `TELEGRAM_CERTIFICATE_PATH` | | A self-signed certificate to upload with the webhook |
| `TELEGRAM_ALLOWED_UPDATES` | Telegram's default | The update types to receive, separated by commas. Unset, an empty list is sent, which also clears a list Telegram was given before |
| `TELEGRAM_WEBHOOK_MAX_CONNECTIONS` | Telegram's default, 40 | How many connections Telegram may open to the webhook |
| `TELEGRAM_API_BASE_URL` | `https://api.telegram.org` | Another Bot API server, such as a local one |
| `TELEGRAM_WEBHOOK_PATH` | `/telegram/{bot}/webhook` | The webhook route's path |

Other bots take the same variables with their name after `TELEGRAM_`, such as `TELEGRAM_SUPPORT_BOT_TOKEN` and `TELEGRAM_SUPPORT_WEBHOOK_SECRET`. `telegrambot.New` takes functions that change the `telegrambot.Config` read from them.

The application refuses to start when the configuration is wrong: a token that isn't one, a bot without a token, a command name Telegram doesn't accept, two commands with the same name, a pattern that doesn't compile, and so on.

## Differences from the Laravel package

- **The webhook route:** the package registers it, with the secret token check, where the Laravel package leaves the route to you and suggests a token in its path. A token in the path ends up in access logs; a configured `TELEGRAM_WEBHOOK_URL` may still hold one, and the commands print it as `<token>`.
- **Unknown commands:** they run `/help` only in private chats or when they name the bot, not in every chat, so a bot in a group doesn't answer other bots' commands. Commands addressed to another bot are ignored when the bot's username is set.
- **Commands run once per message, for new messages only:** edited messages and channel posts don't run them again. Offsets are counted in UTF-16, as Telegram counts them, so commands after an emoji work.
- **Handlers by update type and `UpdateReceived`:** the Laravel package 3.x has only the `UpdateWasReceived` event; handlers come from the SDK's later versions.
- **Commands are configured, not added at runtime:** there is no `addCommand` or `removeCommand`, and `command_groups` and `shared_commands` are Go slices you concatenate. Commands are values, so there is no dependency resolution from the container.
- **Parameters:** methods take `telegrambot.Params` maps as the PHP SDK takes arrays, and return typed results. The typed objects cover the common fields; `Update.Raw` holds the update as Telegram sent it.
- **Downloads:** `DownloadFile` downloads a file without exposing the URL, which holds the token, instead of a URL helper.
- **Patterns:** they ignore case as the PHP SDK's do, but without its `x` flag, so a space in an expression counts.
- **Not ported:** asynchronous requests (use goroutines or queued jobs), `getLastResponse`, the `telegram:publish` command (configuration comes from the environment), custom HTTP client handlers (requests go through Laravel Go's HTTP client and its fakes), Telegram Passport (`Message.PassportData` holds its JSON), and the `Emojify` helper.

## Contributing

Contributions are welcome, from bug reports to the features of the Laravel package that aren't ported yet. If you use the package and miss something, open an issue or send a pull request. [CONTRIBUTING.md](CONTRIBUTING.md) explains how to run the checks.

## License

MIT. See [LICENSE.md](LICENSE.md).
