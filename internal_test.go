package telegrambot

import (
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestUpdateTypes(t *testing.T) {
	m := &Message{Chat: Chat{ID: 1}, From: &User{ID: 2}}
	user := User{ID: 3}
	chat := Chat{ID: 4}
	member := &ChatMemberUpdated{Chat: chat, From: user}
	for want, test := range map[string]struct {
		update   Update
		chat     int64
		from     int64
		hasMsg   bool
		withFrom bool
	}{
		"message":              {Update{Message: m}, 1, 2, true, true},
		"edited_message":       {Update{EditedMessage: m}, 1, 2, true, true},
		"channel_post":         {Update{ChannelPost: m}, 1, 2, true, true},
		"edited_channel_post":  {Update{EditedChannelPost: m}, 1, 2, true, true},
		"business_message":     {Update{BusinessMessage: m}, 1, 2, true, true},
		"inline_query":         {Update{InlineQuery: &InlineQuery{From: user}}, 0, 3, false, true},
		"chosen_inline_result": {Update{ChosenInlineResult: &ChosenInlineResult{From: user}}, 0, 3, false, true},
		"callback_query":       {Update{CallbackQuery: &CallbackQuery{From: user, Message: m}}, 1, 3, true, true},
		"shipping_query":       {Update{ShippingQuery: &ShippingQuery{From: user}}, 0, 3, false, true},
		"pre_checkout_query":   {Update{PreCheckoutQuery: &PreCheckoutQuery{From: user}}, 0, 3, false, true},
		"poll":                 {Update{Poll: &Poll{}}, 0, 0, false, false},
		"poll_answer":          {Update{PollAnswer: &PollAnswer{User: &user, VoterChat: &chat}}, 4, 3, false, true},
		"my_chat_member":       {Update{MyChatMember: member}, 4, 3, false, true},
		"chat_member":          {Update{ChatMember: member}, 4, 3, false, true},
		"chat_join_request":    {Update{ChatJoinRequest: &ChatJoinRequest{Chat: chat, From: user}}, 4, 3, false, true},
		"message_reaction":     {Update{Raw: []byte(`{"update_id":1,"message_reaction":{}}`)}, 0, 0, false, false},
		"":                     {Update{Raw: []byte(`not json`)}, 0, 0, false, false},
	} {
		u := test.update
		if got := u.Type(); got != want {
			t.Errorf("Type() = %q, want %q", got, want)
		}
		if got := u.EffectiveMessage() != nil; got != test.hasMsg {
			t.Errorf("%s: EffectiveMessage() = %v", want, u.EffectiveMessage())
		}
		if got := u.EffectiveChat(); test.chat == 0 && got != nil || test.chat != 0 && (got == nil || got.ID != test.chat) {
			t.Errorf("%s: EffectiveChat() = %+v", want, got)
		}
		if got := u.EffectiveUser(); !test.withFrom && got != nil || test.withFrom && (got == nil || got.ID != test.from) {
			t.Errorf("%s: EffectiveUser() = %+v", want, got)
		}
	}

	var none *Update
	if none.Type() != "" || none.EffectiveMessage() != nil || none.EffectiveChat() != nil || none.EffectiveUser() != nil {
		t.Error("a nil update isn't empty")
	}
	inline := Update{CallbackQuery: &CallbackQuery{From: user, InlineMessageID: "x"}}
	if inline.EffectiveMessage() != nil || inline.EffectiveChat() != nil {
		t.Error("an inline button has a message")
	}
}

func TestMessageTypes(t *testing.T) {
	for want, m := range map[string]Message{
		"text":             {Text: "x", Photo: []PhotoSize{{}}},
		"animation":        {Animation: &Animation{}, Document: &Document{}},
		"audio":            {Audio: &Audio{}},
		"document":         {Document: &Document{}},
		"photo":            {Photo: []PhotoSize{{}}},
		"sticker":          {Sticker: &Sticker{}},
		"video":            {Video: &Video{}},
		"video_note":       {VideoNote: &VideoNote{}},
		"voice":            {Voice: &Voice{}},
		"contact":          {Contact: &Contact{}},
		"dice":             {Dice: &Dice{}},
		"poll":             {Poll: &Poll{}},
		"venue":            {Venue: &Venue{}, Location: &Location{}},
		"location":         {Location: &Location{}},
		"new_chat_members": {NewChatMembers: []User{{}}},
		"left_chat_member": {LeftChatMember: &User{}},
		"new_chat_title":   {NewChatTitle: "x"},
		"pinned_message":   {PinnedMessage: &Message{}},
		"web_app_data":     {WebAppData: &WebAppData{}},
		"":                 {},
	} {
		if got := m.Type(); got != want {
			t.Errorf("Type() = %q, want %q", got, want)
		}
	}
	var none *Message
	if none.Type() != "" || none.EntityText(MessageEntity{}) != "" || invocations(none) != nil {
		t.Error("a nil message isn't empty")
	}
}

func TestParseUpdateKeepsTheRawUpdate(t *testing.T) {
	raw := []byte(` {"update_id":7,"message":{"message_id":1,"chat":{"id":-1001234567890123,"type":"supergroup"},"date":1,"text":"x"}} `)
	update, err := ParseUpdate(raw)
	if err != nil || update.UpdateID != 7 || update.Message.Chat.ID != -1001234567890123 || string(update.Raw) != strings.TrimSpace(string(raw)) {
		t.Fatalf("update = %+v, err = %v", update, err)
	}
	raw[3] = 'X'
	if strings.Contains(string(update.Raw), "X") {
		t.Fatal("Raw shares the caller's bytes")
	}
	for _, bad := range []string{"", " \n", "null x", `{"message":5}`} {
		if _, err := ParseUpdate([]byte(bad)); !errors.Is(err, ErrBadUpdate) {
			t.Errorf("ParseUpdate(%q) = %v", bad, err)
		}
	}
}

func TestSlice16(t *testing.T) {
	text := encode16("a👋b")
	for _, test := range []struct {
		start, end int
		want       string
		ok         bool
	}{
		{0, 1, "a", true},
		{1, 3, "👋", true},
		{0, 4, "a👋b", true},
		{3, 4, "b", true},
		{4, 4, "", true},
		{0, 5, "", false},
		{-1, 1, "", false},
		{2, 1, "", false},
	} {
		if got, ok := slice16(text, test.start, test.end); got != test.want || ok != test.ok {
			t.Errorf("slice16(%d, %d) = %q, %v", test.start, test.end, got, ok)
		}
	}
}

func TestInvocations(t *testing.T) {
	m := &Message{
		Text: "hi /One@Bot a b /two",
		Entities: []MessageEntity{
			{Type: "bot_command", Offset: 16, Length: 4},
			{Type: "bold", Offset: 0, Length: 2},
			{Type: "bot_command", Offset: 3, Length: 8},
		},
	}
	got := invocations(m)
	if len(got) != 2 || got[0] != (invocation{name: "one", mention: "Bot", mentioned: true, arguments: "a b"}) || got[1] != (invocation{name: "two"}) {
		t.Fatalf("invocations = %+v", got)
	}

	overlapping := &Message{Text: "/abc def", Entities: []MessageEntity{{Type: "bot_command", Offset: 0, Length: 4}, {Type: "bot_command", Offset: 2, Length: 1}}}
	if got := invocations(overlapping); len(got) != 1 || got[0].arguments != "" {
		t.Fatalf("overlapping = %+v", got)
	}
	caption := &Message{Caption: "/go now", CaptionEntities: []MessageEntity{{Type: "bot_command", Offset: 0, Length: 3}}, Entities: []MessageEntity{{Type: "bot_command", Offset: 0, Length: 1}}}
	if got := invocations(caption); len(got) != 1 || got[0].name != "go" || got[0].arguments != "now" {
		t.Fatalf("caption = %+v", got)
	}
}

func TestCompilePattern(t *testing.T) {
	re, err := compilePattern(` {a}  {b: \d+} {c:[x-z]{2}} `)
	if err != nil {
		t.Fatal(err)
	}
	r := &registered{args: re}
	for text, want := range map[string]string{
		"1 2 xy":  "a=1 b=2 c=xy",
		"1 2":     "a=1 b=2",
		"1 x 2":   "a=1",
		"":        "",
		"1 2 ab":  "a=1 b=2",
		"1\n2 yz": "a=1 b=2 c=yz",
	} {
		args := r.arguments(text)
		var parts []string
		for _, name := range []string{"a", "b", "c"} {
			if value, ok := args[name]; ok {
				parts = append(parts, name+"="+value)
			}
		}
		if got := strings.Join(parts, " "); got != want {
			t.Errorf("arguments(%q) = %q, want %q", text, got, want)
		}
	}
	if args := (&registered{}).arguments("x"); args == nil || len(args) != 0 {
		t.Errorf("without a pattern, arguments = %v", args)
	}
	for _, bad := range []string{"", "  ", "{}", "{a}x", "{a", "{a {b}"} {
		if _, err := compilePattern(bad); err == nil {
			t.Errorf("compilePattern(%q) succeeded", bad)
		}
	}
}

func TestEnvName(t *testing.T) {
	for name, want := range map[string]string{"support": "SUPPORT", "news-feed": "NEWS_FEED", "Bot_2": "BOT_2", "a.b": "A_B"} {
		if got := envName(name); got != want {
			t.Errorf("envName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestKeyboardsEncodeAsTelegramExpects(t *testing.T) {
	query := ""
	for value, want := range map[any]string{
		"inline":  `{"inline_keyboard":[[{"text":"A","callback_data":"a"},{"text":"B","url":"https://b"}],[{"text":"S","switch_inline_query":""}]]}`,
		"empty":   `{"inline_keyboard":[]}`,
		"reply":   `{"keyboard":[[{"text":"Share","request_contact":true}]],"resize_keyboard":true,"one_time_keyboard":true}`,
		"remove":  `{"remove_keyboard":true,"selective":true}`,
		"remove0": `{"remove_keyboard":true}`,
		"force":   `{"force_reply":true,"input_field_placeholder":"Name"}`,
		"force0":  `{"force_reply":true,"selective":true}`,
		"fileurl": `"https://x/y.png"`,
		"fileid":  `"AgAD"`,
	} {
		v := map[any]any{
			"inline":  InlineKeyboard{{CallbackButton("A", "a"), URLButton("B", "https://b")}, {{Text: "S", SwitchInlineQuery: &query}}},
			"empty":   InlineKeyboard(nil),
			"reply":   ReplyKeyboard{Keyboard: [][]KeyboardButton{{{Text: "Share", RequestContact: true}}}, ResizeKeyboard: true, OneTimeKeyboard: true},
			"remove":  RemoveKeyboard{Selective: true},
			"remove0": RemoveKeyboard{},
			"force":   ForceReply{InputFieldPlaceholder: "Name"},
			"force0":  ForceReply{Selective: true},
			"fileurl": FileURL("https://x/y.png"),
			"fileid":  FileID("AgAD"),
		}[value]
		got, err := json.Marshal(v, json.Deterministic(true))
		if err != nil || string(got) != want {
			t.Errorf("%s = %s, %v; want %s", value, got, err, want)
		}
	}
	for _, file := range []InputFile{FilePath("a.png"), FileData([]byte("x"), "x"), {}} {
		if _, err := json.Marshal(file); err == nil {
			t.Errorf("%+v encoded", file)
		}
	}
}

func TestPollTimeout(t *testing.T) {
	for _, test := range []struct {
		method string
		params Params
		want   time.Duration
	}{
		{"getUpdates", Params{"timeout": 30}, 30 * time.Second},
		{"getUpdates", Params{"timeout": "5"}, 5 * time.Second},
		{"getUpdates", nil, 0},
		{"sendMessage", Params{"timeout": 30}, 0},
	} {
		if got := pollTimeout(test.method, test.params); got != test.want {
			t.Errorf("pollTimeout(%s, %v) = %s", test.method, test.params, got)
		}
	}
}

type roundTripper func(req *http.Request) (*http.Response, error)

func (rt roundTripper) RoundTrip(req *http.Request) (*http.Response, error) { return rt(req) }

func TestTokenTransport(t *testing.T) {
	const token = "1:abc"
	var sent []string
	next := roundTripper(func(req *http.Request) (*http.Response, error) {
		sent = append(sent, req.URL.Path)
		if strings.Contains(req.URL.Path, "fail") {
			return nil, &url.Error{Op: "Post", URL: req.URL.String(), Err: errors.New("refused")}
		}
		return &http.Response{StatusCode: 200, Request: req}, nil
	})
	bot := &Bot{cfg: BotConfig{Token: token}}

	plain, _ := http.NewRequest("GET", "https://api/bot/getMe", nil)
	res, _ := tokenTransport{next}.RoundTrip(plain)
	if sent[0] != "/bot/getMe" || res.Request != plain {
		t.Fatalf("without a token, sent %q", sent)
	}

	req, _ := http.NewRequestWithContext(bot.context(t.Context()), "GET", "https://api/bot/getMe/bot/x", nil)
	res, _ = tokenTransport{next}.RoundTrip(req)
	if sent[1] != "/bot"+token+"/getMe/bot/x" || res.Request.URL.Path != "/bot/getMe/bot/x" {
		t.Fatalf("sent %q, the response points at %s", sent, res.Request.URL)
	}

	failing, _ := http.NewRequestWithContext(bot.context(t.Context()), "GET", "https://api/bot/fail", nil)
	_, err := tokenTransport{next}.RoundTrip(failing)
	if err == nil || strings.Contains(err.Error(), token) || !strings.Contains(err.Error(), "<token>") || errors.Unwrap(err) == nil {
		t.Fatalf("err = %v", err)
	}

	redirected, _ := http.NewRequest("GET", "https://api/bot"+token+"/getMe", nil)
	if got := withoutToken(redirected, token); strings.Contains(got.URL.Path, token) || got == redirected {
		t.Fatalf("withoutToken = %s", got.URL)
	}
	if got := withoutToken(plain, token); got != plain {
		t.Fatal("withoutToken copied a request without the token")
	}
	if err := bot.redact(errors.New("no secret here")); err.Error() != "no secret here" {
		t.Fatalf("redact = %v", err)
	}
	if bot.redact(nil) != nil {
		t.Fatal("redact(nil) isn't nil")
	}
}

func TestMergeLeavesItsInputsAlone(t *testing.T) {
	base := Params{"a": 1}
	extra := Params{"a": 2, "b": 3}
	out := merge(base, []Params{extra, nil})
	if out["a"] != 2 || out["b"] != 3 || base["a"] != 1 || len(base) != 1 {
		t.Fatalf("out = %v, base = %v", out, base)
	}
}
