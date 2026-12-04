package telegrambot

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"unicode/utf16"
)

// ErrBadUpdate is the error of an update that doesn't decode.
var ErrBadUpdate = errors.New("telegram: the update doesn't decode")

// ParseUpdate decodes an update from the JSON Telegram sends.
func ParseUpdate(data []byte) (*Update, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: it is empty", ErrBadUpdate)
	}
	var update Update
	if err := json.Unmarshal(data, &update); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadUpdate, err)
	}
	update.Raw = jsontext.Value(bytes.Clone(data))

	return &update, nil
}

// Type returns the kind of the update, as Telegram names its field, such as
// "message" or "callback_query". For a kind this package doesn't decode,
// such as "message_reaction", it reads the name from Raw.
func (u *Update) Type() string {
	if u == nil {
		return ""
	}
	switch {
	case u.Message != nil:
		return "message"
	case u.EditedMessage != nil:
		return "edited_message"
	case u.ChannelPost != nil:
		return "channel_post"
	case u.EditedChannelPost != nil:
		return "edited_channel_post"
	case u.BusinessMessage != nil:
		return "business_message"
	case u.InlineQuery != nil:
		return "inline_query"
	case u.ChosenInlineResult != nil:
		return "chosen_inline_result"
	case u.CallbackQuery != nil:
		return "callback_query"
	case u.ShippingQuery != nil:
		return "shipping_query"
	case u.PreCheckoutQuery != nil:
		return "pre_checkout_query"
	case u.Poll != nil:
		return "poll"
	case u.PollAnswer != nil:
		return "poll_answer"
	case u.MyChatMember != nil:
		return "my_chat_member"
	case u.ChatMember != nil:
		return "chat_member"
	case u.ChatJoinRequest != nil:
		return "chat_join_request"
	}

	var fields map[string]jsontext.Value
	if json.Unmarshal(u.Raw, &fields) == nil {
		for name := range fields {
			if name != "update_id" {
				return name
			}
		}
	}

	return ""
}

// EffectiveMessage returns the update's message: a new or edited message or channel
// post, or the message under a pressed button. It is nil for other updates.
func (u *Update) EffectiveMessage() *Message {
	if u == nil {
		return nil
	}
	for _, m := range []*Message{u.Message, u.EditedMessage, u.ChannelPost, u.EditedChannelPost, u.BusinessMessage} {
		if m != nil {
			return m
		}
	}
	if u.CallbackQuery != nil {
		return u.CallbackQuery.Message
	}

	return nil
}

// EffectiveChat returns the chat the update happened in, or nil, as for an inline
// query.
func (u *Update) EffectiveChat() *Chat {
	if m := u.EffectiveMessage(); m != nil {
		return &m.Chat
	}
	if u == nil {
		return nil
	}
	switch {
	case u.MyChatMember != nil:
		return &u.MyChatMember.Chat
	case u.ChatMember != nil:
		return &u.ChatMember.Chat
	case u.ChatJoinRequest != nil:
		return &u.ChatJoinRequest.Chat
	case u.PollAnswer != nil:
		return u.PollAnswer.VoterChat
	}

	return nil
}

// EffectiveUser returns the user the update came from, or nil, as for a channel post.
func (u *Update) EffectiveUser() *User {
	if u == nil {
		return nil
	}
	switch {
	case u.CallbackQuery != nil:
		return &u.CallbackQuery.From
	case u.InlineQuery != nil:
		return &u.InlineQuery.From
	case u.ChosenInlineResult != nil:
		return &u.ChosenInlineResult.From
	case u.ShippingQuery != nil:
		return &u.ShippingQuery.From
	case u.PreCheckoutQuery != nil:
		return &u.PreCheckoutQuery.From
	case u.PollAnswer != nil:
		return u.PollAnswer.User
	case u.MyChatMember != nil:
		return &u.MyChatMember.From
	case u.ChatMember != nil:
		return &u.ChatMember.From
	case u.ChatJoinRequest != nil:
		return &u.ChatJoinRequest.From
	}
	if m := u.EffectiveMessage(); m != nil {
		return m.From
	}

	return nil
}

// Type returns what the message holds, such as "text", "photo" or
// "location", or "" for a kind this package doesn't name.
func (m *Message) Type() string {
	if m == nil {
		return ""
	}
	switch {
	case m.Text != "":
		return "text"
	case m.Animation != nil:
		return "animation"
	case m.Audio != nil:
		return "audio"
	case m.Document != nil:
		return "document"
	case len(m.Photo) > 0:
		return "photo"
	case m.Sticker != nil:
		return "sticker"
	case m.Video != nil:
		return "video"
	case m.VideoNote != nil:
		return "video_note"
	case m.Voice != nil:
		return "voice"
	case m.Contact != nil:
		return "contact"
	case m.Dice != nil:
		return "dice"
	case m.Poll != nil:
		return "poll"
	case m.Venue != nil:
		return "venue"
	case m.Location != nil:
		return "location"
	case len(m.NewChatMembers) > 0:
		return "new_chat_members"
	case m.LeftChatMember != nil:
		return "left_chat_member"
	case m.NewChatTitle != "":
		return "new_chat_title"
	case m.PinnedMessage != nil:
		return "pinned_message"
	case m.WebAppData != nil:
		return "web_app_data"
	}

	return ""
}

// EntityText returns the part of the message's text, or of its caption
// when the message has no text, that entity covers.
func (m *Message) EntityText(entity MessageEntity) string {
	if m == nil {
		return ""
	}
	text := m.Text
	if text == "" {
		text = m.Caption
	}
	part, _ := slice16(encode16(text), entity.Offset, entity.Offset+entity.Length)

	return part
}

func encode16(s string) []uint16 { return utf16.Encode([]rune(s)) }

// slice16 returns text from start to end, counted in UTF-16 code units as
// Telegram counts entity offsets, and false when they fall outside it.
func slice16(text []uint16, start, end int) (string, bool) {
	if start < 0 || end < start || end > len(text) {
		return "", false
	}

	return string(utf16.Decode(text[start:end])), true
}
