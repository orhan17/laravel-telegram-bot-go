package telegrambot

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/event"
)

// HandlerFunc handles an update or runs a command.
type HandlerFunc func(c *Context) error

// Handler runs for the updates of one type.
type Handler struct {
	// Type is the update type, as Telegram names its field, such as
	// "message" or "callback_query"; a message type after a dot, such as
	// "message.photo" or "message.successful_payment"; or "*" for every
	// update. The message types are those of [Message.Type] and the PHP
	// SDK's, and the application refuses to start with another one, which
	// would never run.
	Type   string
	Handle HandlerFunc
}

// On returns a handler for the updates of updateType. See [Handler.Type].
func On(updateType string, handle HandlerFunc) Handler {
	return Handler{Type: updateType, Handle: handle}
}

// OnMessage handles new messages, except those that ran a command.
func OnMessage(handle HandlerFunc) Handler { return On("message", handle) }

// OnEditedMessage handles edited messages.
func OnEditedMessage(handle HandlerFunc) Handler { return On("edited_message", handle) }

// OnChannelPost handles new posts in channels the bot is in.
func OnChannelPost(handle HandlerFunc) Handler { return On("channel_post", handle) }

// OnCallbackQuery handles presses of inline keyboard buttons.
func OnCallbackQuery(handle HandlerFunc) Handler { return On("callback_query", handle) }

// OnInlineQuery handles inline queries.
func OnInlineQuery(handle HandlerFunc) Handler { return On("inline_query", handle) }

// OnMyChatMember handles changes of the bot's own status in a chat, such as
// a user blocking it.
func OnMyChatMember(handle HandlerFunc) Handler { return On("my_chat_member", handle) }

// OnAny handles every update.
func OnAny(handle HandlerFunc) Handler { return On("*", handle) }

var handlerTypePattern = regexp.MustCompile(`^(\*|[a-z_]+(\.[a-z_]+)?)$`)

func checkHandlers(handlers []Handler, where string) error {
	for _, handler := range handlers {
		if !handlerTypePattern.MatchString(handler.Type) {
			return fmt.Errorf("telegram: %s: %q isn't an update type such as \"message\", \"message.photo\" or \"*\"", where, handler.Type)
		}
		if _, messageType, typed := strings.Cut(handler.Type, "."); typed && messageTypes[messageType] == "" {
			return fmt.Errorf("telegram: %s: the %s handler would never run: %q isn't a message type, such as \"photo\" or \"successful_payment\"", where, handler.Type, messageType)
		}
		if handler.Handle == nil {
			return fmt.Errorf("telegram: %s: the %s handler has no function", where, handler.Type)
		}
	}

	return nil
}

func (h Handler) matches(u *Update, commandRan bool) bool {
	if h.Type == "*" {
		return true
	}
	updateType, messageType, typed := strings.Cut(h.Type, ".")
	if updateType != u.Type() {
		return false
	}
	if updateType == "message" && commandRan {
		return false
	}

	return !typed || u.EffectiveMessage().Type() == messageTypes[messageType]
}

// UpdateReceived is the event of every update a bot receives, by webhook or
// by telegram:poll, before its commands and handlers run.
type UpdateReceived struct {
	Bot    string
	Update *Update
}

// Context is what a command or a handler receives: the update, the bot, and
// for a command its arguments. It is a context.Context too, so it carries the
// application to queries, events and jobs.
type Context struct {
	context.Context
	Bot    *Bot
	Update *Update
	// Command is the name of the running command, without the slash.
	Command string
	// Arguments is the text after the command, up to the next command.
	Arguments string
	// Args are the arguments the command's Pattern names. A missing one
	// is absent.
	Args map[string]string

	depth int
}

// Chat returns the chat of the update, or nil.
func (c *Context) Chat() *Chat { return c.Update.EffectiveChat() }

// From returns the user the update came from, or nil.
func (c *Context) From() *User { return c.Update.EffectiveUser() }

// Message returns the message of the update, or nil.
func (c *Context) Message() *Message { return c.Update.EffectiveMessage() }

// Arg returns the named argument, or "".
func (c *Context) Arg(name string) string { return c.Args[name] }

// ErrNoChat is the error of a reply to an update that has no chat, such as
// an inline query.
var ErrNoChat = errors.New("telegram: the update has no chat to reply in")

// Reply sends text to the update's chat, in the same forum topic. params
// adds other sendMessage parameters, such as "reply_markup".
func (c *Context) Reply(text string, params ...Params) (*Message, error) {
	return c.ReplyWith("sendMessage", merge(Params{"text": text}, params))
}

// ReplyWith calls a send method, such as "sendPhoto" or "sendLocation", with
// the update's chat, as the PHP SDK's replyWith methods do:
//
//	c.ReplyWith("sendPhoto", telegrambot.Params{"photo": telegrambot.FilePath("storage/app/chart.png")})
//
// A reply to a business message takes its business_connection_id too, so
// it goes out on behalf of the business account.
func (c *Context) ReplyWith(method string, params Params) (*Message, error) {
	params, err := c.inChat(params)
	if err != nil {
		return nil, err
	}

	return c.Bot.Call[*Message](c, method, params)
}

// ReplyWithPhoto sends a photo to the update's chat.
func (c *Context) ReplyWithPhoto(photo InputFile, params ...Params) (*Message, error) {
	return c.ReplyWith("sendPhoto", merge(Params{"photo": photo}, params))
}

// ReplyWithDocument sends a file to the update's chat.
func (c *Context) ReplyWithDocument(document InputFile, params ...Params) (*Message, error) {
	return c.ReplyWith("sendDocument", merge(Params{"document": document}, params))
}

// ReplyWithChatAction shows a status such as "typing" or "upload_photo" in
// the update's chat for a few seconds.
func (c *Context) ReplyWithChatAction(action string) error {
	params, err := c.inChat(Params{"action": action})
	if err != nil {
		return err
	}
	_, err = c.Bot.Call[bool](c, "sendChatAction", params)

	return err
}

// AnswerCallbackQuery answers the pressed button of a callback query, which
// stops its loading indicator. params may add "text" and "show_alert".
func (c *Context) AnswerCallbackQuery(params ...Params) error {
	if c.Update == nil || c.Update.CallbackQuery == nil {
		return errors.New("telegram: the update isn't a callback query")
	}
	_, err := c.Bot.Call[bool](c, "answerCallbackQuery", merge(Params{"callback_query_id": c.Update.CallbackQuery.ID}, params))

	return err
}

// TriggerCommand runs another of the bot's commands with this update, such
// as /help from /start. Its arguments are this command's.
func (c *Context) TriggerCommand(name string) error {
	if c.Bot == nil || c.Bot.commands == nil {
		return errors.New("telegram: the context has no bot with commands")
	}
	command, ok := c.Bot.commands.byName[strings.ToLower(name)]
	if !ok {
		return fmt.Errorf("telegram: the %s bot has no /%s command", c.Bot.name, name)
	}
	if c.depth >= 8 {
		return fmt.Errorf("telegram: /%s triggered commands more than 8 deep", c.Command)
	}

	next := *c
	next.Command, next.Args, next.depth = command.Name(), command.arguments(c.Arguments), c.depth+1

	return command.Handle(&next)
}

func (c *Context) inChat(params Params) (Params, error) {
	chat := c.Chat()
	if chat == nil {
		return nil, ErrNoChat
	}
	defaults := Params{"chat_id": chat.ID}
	if m := c.Message(); m != nil && m.IsTopicMessage && m.MessageThreadID != 0 {
		defaults["message_thread_id"] = m.MessageThreadID
	}
	if m := c.Message(); m != nil && m.BusinessConnectionID != "" {
		defaults["business_connection_id"] = m.BusinessConnectionID
	}

	return merge(defaults, []Params{params}), nil
}

// merge returns base with each of params over it.
func merge(base Params, params []Params) Params {
	out := Params{}
	for _, p := range append([]Params{base}, params...) {
		for key, value := range p {
			out[key] = value
		}
	}

	return out
}

// HandleUpdate runs everything that handles an update: the UpdateReceived
// event, then the commands in a message, then the handlers of its type. A
// failing or panicking listener, command or handler is reported and doesn't
// stop the others. The webhook and telegram:poll call it; call it yourself
// for updates you receive another way.
func (b *Bot) HandleUpdate(ctx context.Context, update *Update) {
	if update == nil {
		return
	}
	if b.err != nil {
		laravel.Report(ctx, b.err)
		return
	}

	b.safely(ctx, update, "the UpdateReceived event", func() error {
		return event.Dispatch(ctx, UpdateReceived{Bot: b.name, Update: update})
	})

	commandRan := b.runCommands(ctx, update)

	for _, handler := range b.handlers {
		if handler.matches(update, commandRan) {
			c := &Context{Context: ctx, Bot: b, Update: update}
			b.safely(ctx, update, "the "+handler.Type+" handler", func() error { return handler.Handle(c) })
		}
	}
}

// runCommands runs the commands in a new message and reports whether any
// ran.
// A command the bot doesn't know runs /help, as in the PHP SDK, but only
// in a private chat or when the command names the bot, so the bot keeps
// quiet about other bots' commands in groups.
func (b *Bot) runCommands(ctx context.Context, update *Update) bool {
	ran, helped := false, false
	for _, call := range invocations(update.Message) {
		if call.mentioned && b.cfg.Username != "" && !strings.EqualFold(call.mention, b.cfg.Username) {
			continue
		}
		command, ok := b.commands.byName[call.name]
		if !ok {
			private := update.Message.Chat.Type == "private"
			if b.commands.help == nil || helped || !private && !call.mentioned {
				continue
			}
			command, helped = b.commands.help, true
		}

		c := &Context{Context: ctx, Bot: b, Update: update, Command: command.Name(), Arguments: call.arguments, Args: command.arguments(call.arguments)}
		b.safely(ctx, update, "the /"+command.Name()+" command", func() error { return command.Handle(c) })
		ran = true
	}

	return ran
}

// HandlerError is the error of a command, handler or listener that failed or
// panicked, as the package reports it.
type HandlerError struct {
	Bot      string
	UpdateID int64
	// Handler names what failed, such as "the /start command".
	Handler string
	// Panic is the value the handler panicked with, or nil.
	Panic any
	Err   error
}

func (e *HandlerError) Error() string {
	if e.Panic != nil {
		return fmt.Sprintf("telegram: %s of the %s bot panicked on update %d: %v", e.Handler, e.Bot, e.UpdateID, e.Panic)
	}

	return fmt.Sprintf("telegram: %s of the %s bot failed on update %d: %v", e.Handler, e.Bot, e.UpdateID, e.Err)
}

func (e *HandlerError) Unwrap() error { return e.Err }

// safely runs work and reports its error or panic.
func (b *Bot) safely(ctx context.Context, update *Update, name string, work func() error) {
	failure := &HandlerError{Bot: b.name, UpdateID: update.UpdateID, Handler: name}
	func() {
		defer func() {
			if value := recover(); value != nil {
				failure.Panic = value
				if err, ok := value.(error); ok {
					failure.Err = err
				}
			}
		}()
		failure.Err = work()
	}()

	if failure.Err != nil || failure.Panic != nil {
		laravel.Report(ctx, b.redact(failure))
	}
}
