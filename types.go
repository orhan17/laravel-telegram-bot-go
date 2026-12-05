package telegrambot

import "encoding/json/jsontext"

// Update is an incoming update. At most one of its optional fields is set;
// [Update.Type] tells which. Raw holds the update as Telegram sent it, for
// the fields this package doesn't decode.
type Update struct {
	UpdateID           int64               `json:"update_id"`
	Message            *Message            `json:"message,omitzero"`
	EditedMessage      *Message            `json:"edited_message,omitzero"`
	ChannelPost        *Message            `json:"channel_post,omitzero"`
	EditedChannelPost  *Message            `json:"edited_channel_post,omitzero"`
	BusinessMessage    *Message            `json:"business_message,omitzero"`
	InlineQuery        *InlineQuery        `json:"inline_query,omitzero"`
	ChosenInlineResult *ChosenInlineResult `json:"chosen_inline_result,omitzero"`
	CallbackQuery      *CallbackQuery      `json:"callback_query,omitzero"`
	ShippingQuery      *ShippingQuery      `json:"shipping_query,omitzero"`
	PreCheckoutQuery   *PreCheckoutQuery   `json:"pre_checkout_query,omitzero"`
	Poll               *Poll               `json:"poll,omitzero"`
	PollAnswer         *PollAnswer         `json:"poll_answer,omitzero"`
	MyChatMember       *ChatMemberUpdated  `json:"my_chat_member,omitzero"`
	ChatMember         *ChatMemberUpdated  `json:"chat_member,omitzero"`
	ChatJoinRequest    *ChatJoinRequest    `json:"chat_join_request,omitzero"`

	Raw jsontext.Value `json:"-"`
}

// User is a Telegram user or bot.
type User struct {
	ID           int64  `json:"id"`
	IsBot        bool   `json:"is_bot"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name,omitzero"`
	Username     string `json:"username,omitzero"`
	LanguageCode string `json:"language_code,omitzero"`
	IsPremium    bool   `json:"is_premium,omitzero"`
}

// Chat is a private chat, group, supergroup or channel.
type Chat struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title,omitzero"`
	Username  string `json:"username,omitzero"`
	FirstName string `json:"first_name,omitzero"`
	LastName  string `json:"last_name,omitzero"`
	IsForum   bool   `json:"is_forum,omitzero"`
}

// Message is a message, or a channel post. Fields that hold
// jsontext.Value are as Telegram sent them.
type Message struct {
	MessageID       int64 `json:"message_id"`
	MessageThreadID int64 `json:"message_thread_id,omitzero"`
	// BusinessConnectionID is set on a message of a business account the
	// bot manages. Replies with Context take it, so they go out on behalf
	// of the business account.
	BusinessConnectionID string          `json:"business_connection_id,omitzero"`
	From                 *User           `json:"from,omitzero"`
	SenderChat           *Chat           `json:"sender_chat,omitzero"`
	Date                 int64           `json:"date"`
	Chat                 Chat            `json:"chat"`
	IsTopicMessage       bool            `json:"is_topic_message,omitzero"`
	ReplyToMessage       *Message        `json:"reply_to_message,omitzero"`
	ViaBot               *User           `json:"via_bot,omitzero"`
	EditDate             int64           `json:"edit_date,omitzero"`
	MediaGroupID         string          `json:"media_group_id,omitzero"`
	Text                 string          `json:"text,omitzero"`
	Entities             []MessageEntity `json:"entities,omitzero"`
	Caption              string          `json:"caption,omitzero"`
	CaptionEntities      []MessageEntity `json:"caption_entities,omitzero"`
	Animation            *Animation      `json:"animation,omitzero"`
	Audio                *Audio          `json:"audio,omitzero"`
	Document             *Document       `json:"document,omitzero"`
	Photo                []PhotoSize     `json:"photo,omitzero"`
	Sticker              *Sticker        `json:"sticker,omitzero"`
	Video                *Video          `json:"video,omitzero"`
	VideoNote            *VideoNote      `json:"video_note,omitzero"`
	Voice                *Voice          `json:"voice,omitzero"`
	Contact              *Contact        `json:"contact,omitzero"`
	Dice                 *Dice           `json:"dice,omitzero"`
	Poll                 *Poll           `json:"poll,omitzero"`
	Venue                *Venue          `json:"venue,omitzero"`
	Location             *Location       `json:"location,omitzero"`
	NewChatMembers       []User          `json:"new_chat_members,omitzero"`
	LeftChatMember       *User           `json:"left_chat_member,omitzero"`
	NewChatTitle         string          `json:"new_chat_title,omitzero"`
	PinnedMessage        *Message        `json:"pinned_message,omitzero"`
	WebAppData           *WebAppData     `json:"web_app_data,omitzero"`
	ReplyMarkup          jsontext.Value  `json:"reply_markup,omitzero"`

	Game                  jsontext.Value `json:"game,omitzero"`
	NewChatPhoto          []PhotoSize    `json:"new_chat_photo,omitzero"`
	DeleteChatPhoto       bool           `json:"delete_chat_photo,omitzero"`
	GroupChatCreated      bool           `json:"group_chat_created,omitzero"`
	SupergroupChatCreated bool           `json:"supergroup_chat_created,omitzero"`
	ChannelChatCreated    bool           `json:"channel_chat_created,omitzero"`
	// MigrateToChatID is the new ID of a group that became a supergroup,
	// and MigrateFromChatID the old one, in the supergroup.
	MigrateToChatID              int64              `json:"migrate_to_chat_id,omitzero"`
	MigrateFromChatID            int64              `json:"migrate_from_chat_id,omitzero"`
	Invoice                      *Invoice           `json:"invoice,omitzero"`
	SuccessfulPayment            *SuccessfulPayment `json:"successful_payment,omitzero"`
	PassportData                 jsontext.Value     `json:"passport_data,omitzero"`
	ProximityAlertTriggered      jsontext.Value     `json:"proximity_alert_triggered,omitzero"`
	VideoChatStarted             jsontext.Value     `json:"video_chat_started,omitzero"`
	VideoChatEnded               jsontext.Value     `json:"video_chat_ended,omitzero"`
	VideoChatParticipantsInvited jsontext.Value     `json:"video_chat_participants_invited,omitzero"`
}

// Invoice is an invoice for a payment.
type Invoice struct {
	Title          string `json:"title"`
	Description    string `json:"description"`
	StartParameter string `json:"start_parameter"`
	Currency       string `json:"currency"`
	TotalAmount    int64  `json:"total_amount"`
}

// SuccessfulPayment is a payment the bot received. TotalAmount is in the
// smallest units of Currency, such as cents.
type SuccessfulPayment struct {
	Currency                string         `json:"currency"`
	TotalAmount             int64          `json:"total_amount"`
	InvoicePayload          string         `json:"invoice_payload"`
	ShippingOptionID        string         `json:"shipping_option_id,omitzero"`
	OrderInfo               jsontext.Value `json:"order_info,omitzero"`
	TelegramPaymentChargeID string         `json:"telegram_payment_charge_id"`
	ProviderPaymentChargeID string         `json:"provider_payment_charge_id"`
}

// MessageEntity is a special part of a message's text, such as a command,
// a link or bold text. Offset and Length count UTF-16 code units.
type MessageEntity struct {
	Type          string `json:"type"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
	URL           string `json:"url,omitzero"`
	User          *User  `json:"user,omitzero"`
	Language      string `json:"language,omitzero"`
	CustomEmojiID string `json:"custom_emoji_id,omitzero"`
}

// PhotoSize is one size of a photo or a thumbnail.
type PhotoSize struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	FileSize     int64  `json:"file_size,omitzero"`
}

// Animation is a GIF or a video without sound.
type Animation struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Duration     int    `json:"duration"`
	FileName     string `json:"file_name,omitzero"`
	MimeType     string `json:"mime_type,omitzero"`
	FileSize     int64  `json:"file_size,omitzero"`
}

// Audio is a music file.
type Audio struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Duration     int    `json:"duration"`
	Performer    string `json:"performer,omitzero"`
	Title        string `json:"title,omitzero"`
	FileName     string `json:"file_name,omitzero"`
	MimeType     string `json:"mime_type,omitzero"`
	FileSize     int64  `json:"file_size,omitzero"`
}

// Document is a general file.
type Document struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	FileName     string `json:"file_name,omitzero"`
	MimeType     string `json:"mime_type,omitzero"`
	FileSize     int64  `json:"file_size,omitzero"`
}

// Sticker is a sticker.
type Sticker struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Type         string `json:"type"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Emoji        string `json:"emoji,omitzero"`
	SetName      string `json:"set_name,omitzero"`
	FileSize     int64  `json:"file_size,omitzero"`
}

// Video is a video file.
type Video struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Duration     int    `json:"duration"`
	FileName     string `json:"file_name,omitzero"`
	MimeType     string `json:"mime_type,omitzero"`
	FileSize     int64  `json:"file_size,omitzero"`
}

// VideoNote is a round video message.
type VideoNote struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Length       int    `json:"length"`
	Duration     int    `json:"duration"`
	FileSize     int64  `json:"file_size,omitzero"`
}

// Voice is a voice message.
type Voice struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Duration     int    `json:"duration"`
	MimeType     string `json:"mime_type,omitzero"`
	FileSize     int64  `json:"file_size,omitzero"`
}

// File is a file ready to download with [Bot.DownloadFile].
type File struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	FileSize     int64  `json:"file_size,omitzero"`
	FilePath     string `json:"file_path,omitzero"`
}

// Contact is a phone contact.
type Contact struct {
	PhoneNumber string `json:"phone_number"`
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name,omitzero"`
	UserID      int64  `json:"user_id,omitzero"`
	VCard       string `json:"vcard,omitzero"`
}

// Dice is an animated emoji with a random value.
type Dice struct {
	Emoji string `json:"emoji"`
	Value int    `json:"value"`
}

// Location is a point on the map.
type Location struct {
	Latitude           float64 `json:"latitude"`
	Longitude          float64 `json:"longitude"`
	HorizontalAccuracy float64 `json:"horizontal_accuracy,omitzero"`
	LivePeriod         int     `json:"live_period,omitzero"`
}

// Venue is a place.
type Venue struct {
	Location Location `json:"location"`
	Title    string   `json:"title"`
	Address  string   `json:"address"`
}

// Poll is a poll and its state.
type Poll struct {
	ID              string       `json:"id"`
	Question        string       `json:"question"`
	Options         []PollOption `json:"options"`
	TotalVoterCount int          `json:"total_voter_count"`
	IsClosed        bool         `json:"is_closed"`
	IsAnonymous     bool         `json:"is_anonymous"`
	Type            string       `json:"type"`
}

// PollOption is one answer of a poll.
type PollOption struct {
	Text       string `json:"text"`
	VoterCount int    `json:"voter_count"`
}

// PollAnswer is a user's vote in a non-anonymous poll.
type PollAnswer struct {
	PollID    string `json:"poll_id"`
	VoterChat *Chat  `json:"voter_chat,omitzero"`
	User      *User  `json:"user,omitzero"`
	OptionIDs []int  `json:"option_ids"`
}

// WebAppData is data a Web App sent the bot.
type WebAppData struct {
	Data       string `json:"data"`
	ButtonText string `json:"button_text"`
}

// CallbackQuery is a press of an inline keyboard button. Message is nil for
// a button under an inline message, which InlineMessageID names instead.
type CallbackQuery struct {
	ID              string   `json:"id"`
	From            User     `json:"from"`
	Message         *Message `json:"message,omitzero"`
	InlineMessageID string   `json:"inline_message_id,omitzero"`
	ChatInstance    string   `json:"chat_instance"`
	Data            string   `json:"data,omitzero"`
	GameShortName   string   `json:"game_short_name,omitzero"`
}

// InlineQuery is a query a user typed after the bot's username.
type InlineQuery struct {
	ID       string    `json:"id"`
	From     User      `json:"from"`
	Query    string    `json:"query"`
	Offset   string    `json:"offset"`
	ChatType string    `json:"chat_type,omitzero"`
	Location *Location `json:"location,omitzero"`
}

// ChosenInlineResult is an inline result a user chose.
type ChosenInlineResult struct {
	ResultID        string    `json:"result_id"`
	From            User      `json:"from"`
	Location        *Location `json:"location,omitzero"`
	InlineMessageID string    `json:"inline_message_id,omitzero"`
	Query           string    `json:"query"`
}

// ShippingQuery asks for the shipping options of an invoice.
type ShippingQuery struct {
	ID              string         `json:"id"`
	From            User           `json:"from"`
	InvoicePayload  string         `json:"invoice_payload"`
	ShippingAddress jsontext.Value `json:"shipping_address"`
}

// PreCheckoutQuery asks the bot to confirm a payment.
type PreCheckoutQuery struct {
	ID               string         `json:"id"`
	From             User           `json:"from"`
	Currency         string         `json:"currency"`
	TotalAmount      int64          `json:"total_amount"`
	InvoicePayload   string         `json:"invoice_payload"`
	ShippingOptionID string         `json:"shipping_option_id,omitzero"`
	OrderInfo        jsontext.Value `json:"order_info,omitzero"`
}

// ChatMemberUpdated is a change of a member's status in a chat.
type ChatMemberUpdated struct {
	Chat          Chat           `json:"chat"`
	From          User           `json:"from"`
	Date          int64          `json:"date"`
	OldChatMember jsontext.Value `json:"old_chat_member"`
	NewChatMember jsontext.Value `json:"new_chat_member"`
}

// ChatJoinRequest is a request to join a chat.
type ChatJoinRequest struct {
	Chat       Chat   `json:"chat"`
	From       User   `json:"from"`
	UserChatID int64  `json:"user_chat_id"`
	Date       int64  `json:"date"`
	Bio        string `json:"bio,omitzero"`
}

// WebhookInfo is the state of a bot's webhook.
type WebhookInfo struct {
	URL                          string   `json:"url"`
	HasCustomCertificate         bool     `json:"has_custom_certificate"`
	PendingUpdateCount           int      `json:"pending_update_count"`
	IPAddress                    string   `json:"ip_address,omitzero"`
	LastErrorDate                int64    `json:"last_error_date,omitzero"`
	LastErrorMessage             string   `json:"last_error_message,omitzero"`
	LastSynchronizationErrorDate int64    `json:"last_synchronization_error_date,omitzero"`
	MaxConnections               int      `json:"max_connections,omitzero"`
	AllowedUpdates               []string `json:"allowed_updates,omitzero"`
}

// BotCommand is a command in the menu that setMyCommands sets.
type BotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

// MessageID is the ID of a copied message.
type MessageID struct {
	MessageID int64 `json:"message_id"`
}
