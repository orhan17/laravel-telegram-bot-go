package telegrambot

import "encoding/json/v2"

// InlineKeyboard is a keyboard under a message, in rows of buttons. Give it
// as a "reply_markup" parameter:
//
//	c.Reply("Delete the file?", telegrambot.Params{"reply_markup": telegrambot.InlineKeyboard{
//		{telegrambot.CallbackButton("Yes", "delete:42"), telegrambot.CallbackButton("No", "keep:42")},
//	}})
type InlineKeyboard [][]InlineButton

// MarshalJSON encodes the keyboard as Telegram's InlineKeyboardMarkup.
func (k InlineKeyboard) MarshalJSON() ([]byte, error) {
	rows := [][]InlineButton(k)
	if rows == nil {
		rows = [][]InlineButton{}
	}

	return json.Marshal(struct {
		Rows [][]InlineButton `json:"inline_keyboard"`
	}{rows})
}

// InlineButton is a button of an [InlineKeyboard].
type InlineButton struct {
	Text                         string  `json:"text"`
	URL                          string  `json:"url,omitzero"`
	CallbackData                 string  `json:"callback_data,omitzero"`
	WebApp                       *WebApp `json:"web_app,omitzero"`
	SwitchInlineQuery            *string `json:"switch_inline_query,omitzero"`
	SwitchInlineQueryCurrentChat *string `json:"switch_inline_query_current_chat,omitzero"`
	Pay                          bool    `json:"pay,omitzero"`
}

// WebApp is a Web App a button opens.
type WebApp struct {
	URL string `json:"url"`
}

// CallbackButton returns a button that sends data back to the bot as a
// callback query.
func CallbackButton(text, data string) InlineButton {
	return InlineButton{Text: text, CallbackData: data}
}

// URLButton returns a button that opens url.
func URLButton(text, url string) InlineButton {
	return InlineButton{Text: text, URL: url}
}

// ReplyKeyboard replaces the user's keyboard with buttons that send their
// text.
type ReplyKeyboard struct {
	Keyboard              [][]KeyboardButton `json:"keyboard"`
	IsPersistent          bool               `json:"is_persistent,omitzero"`
	ResizeKeyboard        bool               `json:"resize_keyboard,omitzero"`
	OneTimeKeyboard       bool               `json:"one_time_keyboard,omitzero"`
	InputFieldPlaceholder string             `json:"input_field_placeholder,omitzero"`
	Selective             bool               `json:"selective,omitzero"`
}

// KeyboardButton is a button of a [ReplyKeyboard]. It may ask for the
// user's phone number or location instead of sending its text.
type KeyboardButton struct {
	Text            string  `json:"text"`
	RequestContact  bool    `json:"request_contact,omitzero"`
	RequestLocation bool    `json:"request_location,omitzero"`
	WebApp          *WebApp `json:"web_app,omitzero"`
}

// RemoveKeyboard brings back the user's own keyboard.
type RemoveKeyboard struct {
	Selective bool
}

// MarshalJSON encodes Telegram's ReplyKeyboardRemove.
func (r RemoveKeyboard) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Remove    bool `json:"remove_keyboard"`
		Selective bool `json:"selective,omitzero"`
	}{true, r.Selective})
}

// ForceReply opens a reply to the bot's message, as if the user tapped
// Reply.
type ForceReply struct {
	InputFieldPlaceholder string
	Selective             bool
}

// MarshalJSON encodes Telegram's ForceReply.
func (f ForceReply) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Force       bool   `json:"force_reply"`
		Placeholder string `json:"input_field_placeholder,omitzero"`
		Selective   bool   `json:"selective,omitzero"`
	}{true, f.InputFieldPlaceholder, f.Selective})
}
