package telegrambot_test

import (
	"encoding/json/v2"
	"maps"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	telegrambot "github.com/orhan17/laravel-telegram-bot-go"
	"github.com/orhan17/laravel-telegram-bot-go/telegrambottest"
)

// token is the main bot's token. It must never show up in a URL the HTTP
// client logs, in an error, or in a command's output.
const (
	token        = "123456789:AAH-test_token_secret"
	supportToken = "987654321:BBB-support_token_secret"
)

// env is the environment of the test applications: a main bot and a
// support bot.
func env(extra map[string]string) laraveltest.Option {
	vars := map[string]string{
		"APP_URL":                       "https://bot.example.com",
		"TELEGRAM_BOT_TOKEN":            token,
		"TELEGRAM_BOT_USERNAME":         "AcmeBot",
		"TELEGRAM_BOTS":                 "support",
		"TELEGRAM_SUPPORT_BOT_TOKEN":    supportToken,
		"TELEGRAM_SUPPORT_BOT_USERNAME": "@AcmeSupportBot",
	}
	maps.Copy(vars, extra)

	return laraveltest.Env(vars)
}

func newApp(t testing.TB, configure ...func(cfg *telegrambot.Config)) *laraveltest.Client {
	t.Helper()

	return newAppWith(t, env(nil), configure...)
}

func newAppWith(t testing.TB, option laraveltest.Option, configure ...func(cfg *telegrambot.Config)) *laraveltest.Client {
	t.Helper()

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{telegrambot.New(configure...)},
	}, option)
}

// withCommands adds commands to every bot.
func withCommands(commands ...telegrambot.Command) func(cfg *telegrambot.Config) {
	return func(cfg *telegrambot.Config) { cfg.Commands = append(cfg.Commands, commands...) }
}

// withHandlers adds handlers to every bot.
func withHandlers(handlers ...telegrambot.Handler) func(cfg *telegrambot.Config) {
	return func(cfg *telegrambot.Config) { cfg.Handlers = append(cfg.Handlers, handlers...) }
}

// post posts a raw update to a bot's webhook with its secret, as Telegram
// does.
func post(client *laraveltest.Client, bot, update string) *webtest.Response {
	secret := telegrambot.From(client.Context()).Bot(bot).WebhookSecret()

	return client.WithHeader(telegrambot.SecretHeader, secret).
		PostBody("/telegram/"+bot+"/webhook", "application/json", []byte(update))
}

func fake(t testing.TB, client *laraveltest.Client) *telegrambottest.Fake {
	t.Helper()

	return telegrambottest.New(t, client)
}

// Updates shaped as Telegram sends them.
const (
	startUpdate = `{"update_id":10000,"message":{"message_id":1365,"from":{"id":1111111,"is_bot":false,"first_name":"Test","last_name":"Lastname","username":"Test","language_code":"en"},"chat":{"id":1111111,"first_name":"Test","last_name":"Lastname","username":"Test","type":"private"},"date":1441645532,"text":"/start","entities":[{"offset":0,"length":6,"type":"bot_command"}]}}`

	textUpdate = `{"update_id":10001,"message":{"message_id":1366,"from":{"id":1111111,"is_bot":false,"first_name":"Test"},"chat":{"id":1111111,"first_name":"Test","type":"private"},"date":1441645532,"text":"Hello bot"}}`

	photoUpdate = `{"update_id":10002,"message":{"message_id":1367,"from":{"id":1111111,"is_bot":false,"first_name":"Test"},"chat":{"id":1111111,"first_name":"Test","type":"private"},"date":1441645532,"photo":[{"file_id":"AgADBAADbq","file_unique_id":"AQADbq","file_size":1234,"width":90,"height":67},{"file_id":"AgADBAADbr","file_unique_id":"AQADbr","file_size":11234,"width":320,"height":240}],"caption":"/start from a caption","caption_entities":[{"offset":0,"length":6,"type":"bot_command"}]}}`

	callbackUpdate = `{"update_id":10003,"callback_query":{"id":"4382bfdwdsb323b2d9","from":{"id":1111111,"is_bot":false,"first_name":"Test","username":"Test","language_code":"en"},"message":{"message_id":1368,"from":{"id":123456789,"is_bot":true,"first_name":"Acme","username":"AcmeBot"},"chat":{"id":1111111,"first_name":"Test","type":"private"},"date":1441645532,"text":"Delete the file?"},"chat_instance":"-7466113419874392123","data":"delete:42"}}`

	editedUpdate = `{"update_id":10004,"edited_message":{"message_id":1365,"from":{"id":1111111,"is_bot":false,"first_name":"Test"},"chat":{"id":1111111,"first_name":"Test","type":"private"},"date":1441645532,"edit_date":1441646600,"text":"/start","entities":[{"offset":0,"length":6,"type":"bot_command"}]}}`

	inlineUpdate = `{"update_id":10005,"inline_query":{"id":"134567890097","from":{"id":1111111,"is_bot":false,"first_name":"Test"},"query":"cats","offset":""}}`

	reactionUpdate = `{"update_id":10006,"message_reaction":{"chat":{"id":-1001234567890,"title":"Acme","type":"supergroup"},"message_id":17,"user":{"id":1111111,"is_bot":false,"first_name":"Test"},"date":1441645532,"old_reaction":[],"new_reaction":[{"type":"emoji","emoji":"👍"}]}}`
)

// groupCommand returns a message update in a group with text whose first
// word is a command.
func groupCommand(text string, length int) string {
	return `{"update_id":10007,"message":{"message_id":20,"from":{"id":1111111,"is_bot":false,"first_name":"Test"},"chat":{"id":-1001234567890,"title":"Acme","type":"supergroup"},"date":1441645532,"text":"` + text + `","entities":[{"offset":0,"length":` + itoa(length) + `,"type":"bot_command"}]}}`
}

// privateCommand is groupCommand in a private chat.
func privateCommand(text string, length int) string {
	return `{"update_id":10008,"message":{"message_id":21,"from":{"id":1111111,"is_bot":false,"first_name":"Test"},"chat":{"id":1111111,"first_name":"Test","type":"private"},"date":1441645532,"text":"` + text + `","entities":[{"offset":0,"length":` + itoa(length) + `,"type":"bot_command"}]}}`
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}

	return itoa(n/10) + string(rune('0'+n%10))
}

// jsonValue decodes JSON for a fake's answer.
func jsonValue(raw string) any {
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		panic(err)
	}

	return value
}
