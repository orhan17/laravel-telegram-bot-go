package telegrambot

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
)

// The methods below are typed shortcuts for common Bot API methods. Each
// takes the method's parameters as in Telegram's documentation; use
// [Bot.Call] for the others.

// GetMe returns the bot's own user.
func (b *Bot) GetMe(ctx context.Context) (*User, error) {
	return b.Call[*User](ctx, "getMe", nil)
}

// SendMessage sends a text message.
func (b *Bot) SendMessage(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendMessage", params)
}

// ForwardMessage forwards a message.
func (b *Bot) ForwardMessage(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "forwardMessage", params)
}

// CopyMessage copies a message without a link to the original.
func (b *Bot) CopyMessage(ctx context.Context, params Params) (*MessageID, error) {
	return b.Call[*MessageID](ctx, "copyMessage", params)
}

// SendPhoto sends a photo, in params["photo"].
func (b *Bot) SendPhoto(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendPhoto", params)
}

// SendAudio sends a music file, in params["audio"].
func (b *Bot) SendAudio(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendAudio", params)
}

// SendDocument sends a file, in params["document"].
func (b *Bot) SendDocument(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendDocument", params)
}

// SendVideo sends a video, in params["video"].
func (b *Bot) SendVideo(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendVideo", params)
}

// SendAnimation sends a GIF or a video without sound, in
// params["animation"].
func (b *Bot) SendAnimation(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendAnimation", params)
}

// SendVoice sends a voice message, in params["voice"].
func (b *Bot) SendVoice(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendVoice", params)
}

// SendVideoNote sends a round video, in params["video_note"].
func (b *Bot) SendVideoNote(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendVideoNote", params)
}

// SendSticker sends a sticker, in params["sticker"].
func (b *Bot) SendSticker(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendSticker", params)
}

// SendMediaGroup sends an album, with the files in params["media"].
func (b *Bot) SendMediaGroup(ctx context.Context, params Params) ([]Message, error) {
	return b.Call[[]Message](ctx, "sendMediaGroup", params)
}

// SendLocation sends a point on the map.
func (b *Bot) SendLocation(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendLocation", params)
}

// SendVenue sends a place.
func (b *Bot) SendVenue(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendVenue", params)
}

// SendContact sends a phone contact.
func (b *Bot) SendContact(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendContact", params)
}

// SendPoll sends a poll.
func (b *Bot) SendPoll(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendPoll", params)
}

// SendDice sends an animated emoji with a random value.
func (b *Bot) SendDice(ctx context.Context, params Params) (*Message, error) {
	return b.Call[*Message](ctx, "sendDice", params)
}

// SendChatAction shows a status such as "typing" in a chat.
func (b *Bot) SendChatAction(ctx context.Context, params Params) (bool, error) {
	return b.Call[bool](ctx, "sendChatAction", params)
}

// EditMessageText changes the text of a message. It returns nil for an
// inline message, which Telegram answers with true.
func (b *Bot) EditMessageText(ctx context.Context, params Params) (*Message, error) {
	return b.edited(ctx, "editMessageText", params)
}

// EditMessageCaption changes the caption of a message.
func (b *Bot) EditMessageCaption(ctx context.Context, params Params) (*Message, error) {
	return b.edited(ctx, "editMessageCaption", params)
}

// EditMessageReplyMarkup changes the inline keyboard of a message.
func (b *Bot) EditMessageReplyMarkup(ctx context.Context, params Params) (*Message, error) {
	return b.edited(ctx, "editMessageReplyMarkup", params)
}

// edited calls an edit method, whose result is the message, or true for an
// inline message.
func (b *Bot) edited(ctx context.Context, method string, params Params) (*Message, error) {
	result, err := b.Call[jsontext.Value](ctx, method, params)
	if err != nil || string(result) == "true" {
		return nil, err
	}

	var message *Message
	if err := json.Unmarshal(result, &message); err != nil {
		return nil, fmt.Errorf("telegram: the %s result doesn't decode: %w", method, err)
	}

	return message, nil
}

// DeleteMessage deletes a message.
func (b *Bot) DeleteMessage(ctx context.Context, params Params) (bool, error) {
	return b.Call[bool](ctx, "deleteMessage", params)
}

// AnswerCallbackQuery answers a pressed inline keyboard button.
func (b *Bot) AnswerCallbackQuery(ctx context.Context, params Params) (bool, error) {
	return b.Call[bool](ctx, "answerCallbackQuery", params)
}

// AnswerInlineQuery answers an inline query with results.
func (b *Bot) AnswerInlineQuery(ctx context.Context, params Params) (bool, error) {
	return b.Call[bool](ctx, "answerInlineQuery", params)
}

// GetFile returns a file the bot received, ready for [Bot.DownloadFile].
func (b *Bot) GetFile(ctx context.Context, fileID string) (*File, error) {
	return b.Call[*File](ctx, "getFile", Params{"file_id": fileID})
}

// GetChat returns a chat.
func (b *Bot) GetChat(ctx context.Context, chatID any) (*Chat, error) {
	return b.Call[*Chat](ctx, "getChat", Params{"chat_id": chatID})
}

// SetMyCommands sets the commands in the bot's menu. params may add "scope"
// and "language_code".
func (b *Bot) SetMyCommands(ctx context.Context, commands []BotCommand, params Params) (bool, error) {
	if commands == nil {
		commands = []BotCommand{}
	}

	return b.Call[bool](ctx, "setMyCommands", merge(Params{"commands": commands}, []Params{params}))
}

// GetMyCommands returns the commands in the bot's menu.
func (b *Bot) GetMyCommands(ctx context.Context, params Params) ([]BotCommand, error) {
	return b.Call[[]BotCommand](ctx, "getMyCommands", params)
}

// DeleteMyCommands removes the commands from the bot's menu.
func (b *Bot) DeleteMyCommands(ctx context.Context, params Params) (bool, error) {
	return b.Call[bool](ctx, "deleteMyCommands", params)
}

// GetUpdates returns the bot's waiting updates. It fails while the bot has a
// webhook.
//
// An update that doesn't decode is left out, and doesn't cost the others:
// GetUpdates returns them with an error that joins a [*BadUpdateError] for
// each update left out. Confirm those too, with an offset past their
// UpdateID, or Telegram sends them again.
func (b *Bot) GetUpdates(ctx context.Context, params Params) ([]*Update, error) {
	result, err := b.call(ctx, "getUpdates", params)
	if err != nil {
		return nil, err
	}
	var raw []jsontext.Value
	if err := json.Unmarshal(result, &raw, lenient...); err != nil {
		return nil, fmt.Errorf("telegram: the getUpdates result doesn't decode: %w", err)
	}

	updates := make([]*Update, 0, len(raw))
	var bad []error
	for _, data := range raw {
		update, err := ParseUpdate(data)
		if err != nil {
			var id struct {
				UpdateID int64 `json:"update_id"`
			}
			json.Unmarshal(data, &id, lenient...)
			bad = append(bad, &BadUpdateError{UpdateID: id.UpdateID, Err: err})
			continue
		}
		updates = append(updates, update)
	}

	return updates, errors.Join(bad...)
}

// lenient are the options that read JSON Telegram sent even with invalid
// UTF-8 or a duplicate name, which json/v2 rejects by default.
var lenient = []json.Options{jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true)}

// BadUpdateError is an update in the answer of getUpdates that doesn't
// decode. Err wraps [ErrBadUpdate].
type BadUpdateError struct {
	UpdateID int64
	Err      error
}

func (e *BadUpdateError) Error() string {
	return fmt.Sprintf("telegram: update %d: %s", e.UpdateID, strings.TrimPrefix(e.Err.Error(), "telegram: "))
}

func (e *BadUpdateError) Unwrap() error { return e.Err }

// SetWebhook sets the bot's webhook. telegram:webhook --setup calls it with
// the configuration.
func (b *Bot) SetWebhook(ctx context.Context, params Params) (bool, error) {
	return b.Call[bool](ctx, "setWebhook", params)
}

// DeleteWebhook removes the bot's webhook, optionally with the updates
// waiting for it.
func (b *Bot) DeleteWebhook(ctx context.Context, dropPendingUpdates bool) (bool, error) {
	params := Params{}
	if dropPendingUpdates {
		params["drop_pending_updates"] = true
	}

	return b.Call[bool](ctx, "deleteWebhook", params)
}

// GetWebhookInfo returns the state of the bot's webhook.
func (b *Bot) GetWebhookInfo(ctx context.Context) (*WebhookInfo, error) {
	return b.Call[*WebhookInfo](ctx, "getWebhookInfo", nil)
}
