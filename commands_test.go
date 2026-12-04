package telegrambot_test

import (
	"strings"
	"testing"

	telegrambot "github.com/orhan17/laravel-telegram-bot-go"
	"github.com/orhan17/laravel-telegram-bot-go/telegrambottest"
)

// greet replies with its arguments, so tests read them from the reply.
var greet = telegrambot.NewCommand("greet", "Greet someone", func(c *telegrambot.Context) error {
	age, ok := c.Args["age"]
	if !ok {
		age = "?"
	}
	_, err := c.Reply(c.Command + ":" + c.Arg("name") + ":" + age + ":" + c.Arguments)
	return err
}).WithPattern(`{name} {age: \d+}`).WithAliases("hi")

func replies(bot *telegrambottest.Fake) []string {
	var texts []string
	for _, call := range bot.Calls("sendMessage") {
		texts = append(texts, call.String("text"))
	}

	return texts
}

func TestCommandArgumentsFollowThePattern(t *testing.T) {
	for text, want := range map[string]string{
		"/greet Orhan 30":        "greet:Orhan:30:Orhan 30",
		"/greet Orhan":           "greet:Orhan:?:Orhan",
		"/greet Orhan old":       "greet:Orhan:?:Orhan old",
		"/greet":                 "greet::?:",
		"/greet   Orhan    30  ": "greet:Orhan:30:Orhan    30",
		"/hi Orhan 30":           "greet:Orhan:30:Orhan 30",
		"/GREET Orhan 30":        "greet:Orhan:30:Orhan 30",
	} {
		t.Run(text, func(t *testing.T) {
			client := newApp(t, withCommands(greet))
			bot := fake(t, client)

			length := len(strings.Fields(text)[0])
			post(client, "main", privateCommand(text, length)).AssertOK()

			if got := replies(bot); len(got) != 1 || got[0] != want {
				t.Fatalf("replies = %q, want %q", got, want)
			}
		})
	}
}

func TestCommandsAddressedToAnotherBotAreIgnored(t *testing.T) {
	for text, want := range map[string]int{
		"/start@AcmeBot":   1,
		"/start@acmebot":   1,
		"/start@OtherBot":  0,
		"/start@AcmeBot2":  0,
		"/start@":          0,
		"/start@AcmeBot x": 1,
	} {
		t.Run(text, func(t *testing.T) {
			client := newApp(t, withCommands(start))
			bot := fake(t, client)

			post(client, "main", groupCommand(text, len(strings.Fields(text)[0]))).AssertOK()

			bot.AssertSentTimes("sendMessage", want)
		})
	}
}

func TestWithoutAUsernameAnyMentionRuns(t *testing.T) {
	client := newAppWith(t, env(map[string]string{"TELEGRAM_BOT_USERNAME": ""}), withCommands(start))
	bot := fake(t, client)

	post(client, "main", groupCommand("/start@OtherBot", 15)).AssertOK()

	bot.AssertSentTimes("sendMessage", 1)
}

func TestTheHelpCommandListsTheCommands(t *testing.T) {
	secret := telegrambot.NewCommand("secret", "", func(*telegrambot.Context) error { return nil }).Hide()
	client := newApp(t, withCommands(start, greet, secret))
	bot := fake(t, client)

	post(client, "main", privateCommand("/help", 5)).AssertOK()
	post(client, "main", privateCommand("/listcommands", 13)).AssertOK()

	want := "/start - Start using the bot\n/greet - Greet someone\n/help - Get a list of available commands\n"
	if got := replies(bot); len(got) != 2 || got[0] != want || got[1] != want {
		t.Fatalf("replies = %q, want %q twice", got, want)
	}
}

func TestAnUnknownCommandRunsHelpWhereItIsMeantForTheBot(t *testing.T) {
	for name, test := range map[string]struct {
		update string
		helps  int
	}{
		"private":                 {privateCommand("/nope", 5), 1},
		"private, twice":          {`{"update_id":1,"message":{"message_id":1,"chat":{"id":5,"type":"private"},"date":1,"text":"/nope /nada","entities":[{"offset":0,"length":5,"type":"bot_command"},{"offset":6,"length":5,"type":"bot_command"}]}}`, 1},
		"group":                   {groupCommand("/nope", 5), 0},
		"group, mentioned":        {groupCommand("/nope@AcmeBot", 13), 1},
		"group, another bot":      {groupCommand("/nope@OtherBot", 14), 0},
		"private, another bot's":  {privateCommand("/nope@OtherBot", 14), 0},
		"private, known and help": {privateCommand("/start", 6), 0},
	} {
		t.Run(name, func(t *testing.T) {
			client := newApp(t, withCommands(start))
			bot := fake(t, client)

			post(client, "main", test.update).AssertOK()

			bot.AssertSentTimes("sendMessage", test.helps+strings.Count(test.update, `"/start"`))
			for _, reply := range replies(bot) {
				if !strings.HasPrefix(reply, "/start - ") && !strings.HasPrefix(reply, "Welcome") {
					t.Fatalf("reply %q", reply)
				}
			}
		})
	}
}

func TestWithoutHelpAnUnknownCommandDoesNothing(t *testing.T) {
	client := newApp(t, withCommands(start), func(cfg *telegrambot.Config) { cfg.WithoutHelp = true })
	bot := fake(t, client)

	post(client, "main", privateCommand("/nope", 5)).AssertOK()
	post(client, "main", privateCommand("/help", 5)).AssertOK()

	bot.AssertNothingSent()
	if commands := telegrambot.From(client.Context()).Bot("main").Commands(); len(commands) != 1 {
		t.Fatalf("commands = %v", commands)
	}
}

func TestEveryCommandInAMessageRunsWithItsOwnArguments(t *testing.T) {
	client := newApp(t, withCommands(greet))
	bot := fake(t, client)

	post(client, "main", `{"update_id":1,"message":{"message_id":1,"chat":{"id":5,"type":"private"},"date":1,"text":"/greet Ann 3 /hi Bob 40","entities":[{"offset":13,"length":3,"type":"bot_command"},{"offset":0,"length":6,"type":"bot_command"}]}}`).AssertOK()

	got := replies(bot)
	if len(got) != 2 || got[0] != "greet:Ann:3:Ann 3" || got[1] != "greet:Bob:40:Bob 40" {
		t.Fatalf("replies = %q", got)
	}
}

// Telegram counts offsets in UTF-16 code units, and an emoji takes two.
func TestOffsetsCountUTF16CodeUnits(t *testing.T) {
	client := newApp(t, withCommands(greet))
	bot := fake(t, client)

	post(client, "main", `{"update_id":1,"message":{"message_id":1,"chat":{"id":5,"type":"private"},"date":1,"text":"👋 Привет /greet Ann 3","entities":[{"offset":10,"length":6,"type":"bot_command"}]}}`).AssertOK()

	if got := replies(bot); len(got) != 1 || got[0] != "greet:Ann:3:Ann 3" {
		t.Fatalf("replies = %q", got)
	}
}

func TestEntitiesOutsideTheTextAreIgnored(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)

	for _, entities := range []string{
		`[{"offset":0,"length":60,"type":"bot_command"}]`,
		`[{"offset":-1,"length":3,"type":"bot_command"}]`,
		`[{"offset":3,"length":-2,"type":"bot_command"}]`,
		`[{"offset":1,"length":4,"type":"bot_command"}]`,
		`[{"offset":0,"length":6,"type":"bold"}]`,
		`[{"offset":0,"length":6,"type":"bot_command"},{"offset":2,"length":2,"type":"bot_command"}]`,
	} {
		post(client, "main", `{"update_id":1,"message":{"message_id":1,"from":{"id":5,"is_bot":false,"first_name":"Ann"},"chat":{"id":5,"type":"private"},"date":1,"text":"/start","entities":`+entities+`}}`).AssertOK()
	}

	bot.AssertSentTimes("sendMessage", 1)
	client.AssertNothingReported()
}

func TestACaptionCanHoldACommand(t *testing.T) {
	client := newApp(t, withCommands(start))
	bot := fake(t, client)

	post(client, "main", photoUpdate).AssertOK()

	bot.AssertReplied("Welcome, Test!")
}

func TestACommandCanTriggerAnother(t *testing.T) {
	first := telegrambot.NewCommand("first", "First", func(c *telegrambot.Context) error {
		if err := c.TriggerCommand("nope"); err == nil {
			t.Error("triggering an unknown command succeeded")
		}
		return c.TriggerCommand("GREET")
	}).WithPattern("{name}")
	loops := 0
	loop := telegrambot.NewCommand("loop", "Loop", func(c *telegrambot.Context) error {
		loops++
		return c.TriggerCommand("loop")
	})
	client := newApp(t, withCommands(first, greet, loop))
	bot := fake(t, client)

	post(client, "main", privateCommand("/first Ann 7", 6)).AssertOK().AssertNothingReported()
	post(client, "main", privateCommand("/loop", 5)).AssertOK().
		AssertReportedWhere(func(err *telegrambot.HandlerError) bool {
			return err.Handler == "the /loop command" && strings.Contains(err.Error(), "more than 8 deep")
		})

	if got := replies(bot); len(got) != 1 || got[0] != "greet:Ann:7:Ann 7" {
		t.Fatalf("replies = %q", got)
	}
	if loops != 9 {
		t.Fatalf("/loop ran %d times, want the first run and 8 triggered", loops)
	}
}
