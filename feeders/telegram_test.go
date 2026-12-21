package feeders

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Matrix86/driplane/data"
	"github.com/asaskevich/EventBus"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

// tgFakeInvoker is an in-process tg.Invoker: every RPC is answered by the
// handler, and the response is round-tripped through the TL encoder/decoder
// exactly as a real MTProto response would be.
type tgFakeInvoker struct {
	mu      sync.Mutex
	calls   []bin.Encoder
	handler func(req bin.Encoder) (bin.Encoder, error)
}

func (f *tgFakeInvoker) Invoke(_ context.Context, input bin.Encoder, output bin.Decoder) error {
	f.mu.Lock()
	f.calls = append(f.calls, input)
	f.mu.Unlock()
	resp, err := f.handler(input)
	if err != nil {
		return err
	}
	var b bin.Buffer
	if err := resp.Encode(&b); err != nil {
		return err
	}
	return output.Decode(&b)
}

func (f *tgFakeInvoker) numCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func tgValidConf() map[string]string {
	return map[string]string{
		"telegram.phone_number":   "+391234567",
		"telegram.app_id":         "42",
		"telegram.app_hash":       "deadbeef",
		"telegram.session_folder": "/some/folder",
	}
}

// tgNewTestFeeder builds a Telegram feeder wired to a capture channel and to
// an in-process fake API.
func tgNewTestFeeder(t *testing.T, handler func(req bin.Encoder) (bin.Encoder, error)) (*Telegram, *tgFakeInvoker, chan *data.Message) {
	t.Helper()
	f, err := NewTelegramFeeder(tgValidConf())
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}
	tf := f.(*Telegram)
	bus := EventBus.New()
	tf.setBus(bus)
	tf.setName("telegramfeeder")
	tf.setRuleName("tgrule")
	tf.setID(7)

	if handler == nil {
		handler = func(req bin.Encoder) (bin.Encoder, error) {
			return nil, errors.New("unexpected rpc")
		}
	}
	inv := &tgFakeInvoker{handler: handler}
	tf.api = tg.NewClient(inv)

	ch := make(chan *data.Message, 16)
	if err := bus.Subscribe(tf.GetIdentifier(), func(m *data.Message) { ch <- m }); err != nil {
		t.Fatalf("subscribe: %s", err)
	}
	return tf, inv, ch
}

func tgReceive(t *testing.T, ch chan *data.Message) *data.Message {
	t.Helper()
	select {
	case m := <-ch:
		return m
	case <-time.After(2 * time.Second):
		t.Fatal("no message propagated")
	}
	return nil
}

func tgAssertExtra(t *testing.T, m *data.Message, key string, want interface{}) {
	t.Helper()
	got, ok := m.GetExtra()[key]
	if !ok {
		t.Errorf("extra %q missing", key)
		return
	}
	if got != want {
		t.Errorf("extra %q: expected %#v (%T), got %#v (%T)", key, want, want, got, got)
	}
}

func tgTestUser() *tg.User {
	u := &tg.User{ID: 100}
	u.SetBot(true)
	u.SetContact(true)
	u.SetPremium(true)
	u.SetAccessHash(555)
	u.SetFirstName("John")
	u.SetLastName("Doe")
	u.SetUsername("jdoe")
	u.SetLangCode("it")
	u.SetPhone("3901")
	return u
}

func tgTestChat() *tg.Chat {
	c := &tg.Chat{ID: 200, Title: "my chat", ParticipantsCount: 3, Version: 2, Photo: &tg.ChatPhotoEmpty{}}
	c.SetCreator(true)
	return c
}

func tgTestChannel() *tg.Channel {
	c := &tg.Channel{ID: 300, Title: "my channel", Photo: &tg.ChatPhotoEmpty{}}
	c.SetBroadcast(true)
	c.SetVerified(true)
	c.SetUsername("chanuser")
	c.SetParticipantsCount(99)
	return c
}

func TestTelegramFeederRegistered(t *testing.T) {
	if _, ok := feederFactories["telegramfeeder"]; !ok {
		t.Errorf("telegram feeder should be registered as 'telegramfeeder'")
	}
}

func TestNewTelegramFeederValid(t *testing.T) {
	f, err := NewTelegramFeeder(tgValidConf())
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	tf, ok := f.(*Telegram)
	if !ok {
		t.Fatal("cannot cast to *Telegram")
	}
	if tf.phoneNumber != "+391234567" || tf.appID != 42 || tf.appHash != "deadbeef" || tf.sessionFolder != "/some/folder" {
		t.Errorf("unexpected config: %+v", tf)
	}
	if tf.context == nil || tf.cancelContext == nil {
		t.Errorf("context must be initialised")
	}
}

func TestNewTelegramFeederErrors(t *testing.T) {
	cases := map[string]struct {
		del, key, val string
	}{
		"bad app_id":    {key: "telegram.app_id", val: "notanumber"},
		"zero app_id":   {key: "telegram.app_id", val: "0"},
		"no app_id":     {del: "telegram.app_id"},
		"no phone":      {del: "telegram.phone_number"},
		"empty phone":   {key: "telegram.phone_number", val: ""},
		"no app_hash":   {del: "telegram.app_hash"},
		"empty apphash": {key: "telegram.app_hash", val: ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			conf := tgValidConf()
			if c.del != "" {
				delete(conf, c.del)
			}
			if c.key != "" {
				conf[c.key] = c.val
			}
			f, err := NewTelegramFeeder(conf)
			if err == nil {
				t.Errorf("expected error, got feeder %v", f)
			}
		})
	}
}

func TestTelegramFeederMapsLookup(t *testing.T) {
	tf, _, _ := tgNewTestFeeder(t, nil)

	if _, err := tf.getUserByID(100); err == nil {
		t.Error("expected error for missing user")
	}
	if _, err := tf.getChatByID(200); err == nil {
		t.Error("expected error for missing chat")
	}
	if _, err := tf.getChannelByID(300); err == nil {
		t.Error("expected error for missing channel")
	}

	tf.updateMaps(tg.Entities{
		Users:    map[int64]*tg.User{100: tgTestUser()},
		Chats:    map[int64]*tg.Chat{200: tgTestChat()},
		Channels: map[int64]*tg.Channel{300: tgTestChannel()},
	})

	u, err := tf.getUserByID(100)
	if err != nil || u.ID != 100 {
		t.Errorf("getUserByID: %v %v", u, err)
	}
	c, err := tf.getChatByID(200)
	if err != nil || c.Title != "my chat" {
		t.Errorf("getChatByID: %v %v", c, err)
	}
	ch, err := tf.getChannelByID(300)
	if err != nil || ch.Title != "my channel" {
		t.Errorf("getChannelByID: %v %v", ch, err)
	}
}

func TestTelegramFeederFillExtra(t *testing.T) {
	tf, _, _ := tgNewTestFeeder(t, nil)

	extra := map[string]interface{}{}
	tf.fillExtraFromUser(extra, tgTestUser())
	want := map[string]interface{}{
		"user_bot":           "true",
		"user_isclosefriend": "false",
		"user_iscontact":     "true",
		"user_isdeleted":     "false",
		"user_isfake":        "false",
		"user_id":            "100",
		"user_mutualcontact": "false",
		"user_premium":       "true",
		"user_verified":      "false",
		"user_accesshash":    int64(555),
		"user_firstname":     "John",
		"user_username":      "jdoe",
		"user_language":      "it",
		"user_lastname":      "Doe",
		"user_phone":         "3901",
	}
	for k, v := range want {
		if extra[k] != v {
			t.Errorf("user extra %q: expected %#v got %#v", k, v, extra[k])
		}
	}

	// Optional fields are not set when absent.
	extra = map[string]interface{}{}
	tf.fillExtraFromUser(extra, &tg.User{ID: 1})
	for _, k := range []string{"user_accesshash", "user_firstname", "user_username", "user_language", "user_lastname", "user_phone"} {
		if _, ok := extra[k]; ok {
			t.Errorf("user extra %q should not be set", k)
		}
	}

	extra = map[string]interface{}{}
	tf.fillExtraFromChat(extra, tgTestChat())
	for k, v := range map[string]string{
		"chat_callactive":        "false",
		"chat_creator":           "true",
		"chat_deactivated":       "false",
		"chat_id":                "200",
		"chat_partecipantscount": "3",
		"chat_title":             "my chat",
		"chat_version":           "2",
	} {
		if extra[k] != v {
			t.Errorf("chat extra %q: expected %q got %#v", k, v, extra[k])
		}
	}

	extra = map[string]interface{}{}
	tf.fillExtraFromChannel(extra, tgTestChannel())
	for k, v := range map[string]string{
		"chan_broadcast":         "true",
		"chan_callactive":        "false",
		"chan_creator":           "false",
		"chan_id":                "300",
		"chan_ismegagroup":       "false",
		"chan_title":             "my channel",
		"chan_verified":          "true",
		"chan_partecipantscount": "99",
		"chan_username":          "chanuser",
	} {
		if extra[k] != v {
			t.Errorf("channel extra %q: expected %q got %#v", k, v, extra[k])
		}
	}

	extra = map[string]interface{}{}
	tf.fillExtraFromChannel(extra, &tg.Channel{ID: 1})
	if _, ok := extra["chan_username"]; ok {
		t.Error("chan_username should not be set")
	}
	if _, ok := extra["chan_partecipantscount"]; ok {
		t.Error("chan_partecipantscount should not be set")
	}
}

func TestTelegramFeederGetDocFilename(t *testing.T) {
	tf, _, _ := tgNewTestFeeder(t, nil)
	date := 1700000000
	ts := time.Unix(int64(date), 0).Format(dateLayout)

	cases := []struct {
		name     string
		mime     string
		attrs    []tg.DocumentAttributeClass
		wantName string
		wantExt  string
	}{
		{"png", "image/png", []tg.DocumentAttributeClass{&tg.DocumentAttributeImageSize{}}, "doc9_" + ts + ".png", ".png"},
		{"webp", "image/webp", []tg.DocumentAttributeClass{&tg.DocumentAttributeImageSize{}}, "doc9_" + ts + ".webp", ".webp"},
		{"tiff", "image/tiff", []tg.DocumentAttributeClass{&tg.DocumentAttributeImageSize{}}, "doc9_" + ts + ".tif", ".tif"},
		{"jpg default", "image/whatever", []tg.DocumentAttributeClass{&tg.DocumentAttributeImageSize{}}, "doc9_" + ts + ".jpg", ".jpg"},
		{"animated", "", []tg.DocumentAttributeClass{&tg.DocumentAttributeAnimated{}}, "doc9_" + ts + ".gif", ".gif"},
		{"sticker", "", []tg.DocumentAttributeClass{&tg.DocumentAttributeSticker{}}, "doc9_" + ts + ".webp", ".webp"},
		{"mpeg", "video/mpeg", []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{}}, "doc9_" + ts + ".mpeg", ".mpeg"},
		{"webm video", "video/webm", []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{}}, "doc9_" + ts + ".webm", ".webm"},
		{"ogg video", "video/ogg", []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{}}, "doc9_" + ts + ".ogg", ".ogg"},
		{"mp4 default", "video/x", []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{}}, "doc9_" + ts + ".mp4", ".mp4"},
		{"webm audio", "audio/webm", []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{}}, "doc9_" + ts + ".webm", ".webm"},
		{"aac", "audio/aac", []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{}}, "doc9_" + ts + ".aac", ".aac"},
		{"ogg audio", "audio/ogg", []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{}}, "doc9_" + ts + ".ogg", ".ogg"},
		{"mp3 default", "audio/x", []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{}}, "doc9_" + ts + ".mp3", ".mp3"},
		{"filename only", "", []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: "report.pdf"}}, "report.pdf", ".pdf"},
		{"filename + video", "video/webm", []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: "clip.bin"}, &tg.DocumentAttributeVideo{}}, "clip.bin", ".webm"},
		{"no attributes", "", nil, "doc9_" + ts, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			name, ext := tf.getDocFilename(&tg.Document{ID: 9, Date: date, MimeType: c.mime, Attributes: c.attrs})
			if name != c.wantName || ext != c.wantExt {
				t.Errorf("expected (%q, %q), got (%q, %q)", c.wantName, c.wantExt, name, ext)
			}
		})
	}
}

func TestTelegramFeederGetMediaInfo(t *testing.T) {
	tf, _, _ := tgNewTestFeeder(t, nil)
	date := 1700000000
	ts := time.Unix(int64(date), 0).Format(dateLayout)

	doc := &tg.MessageMediaDocument{}
	doc.SetDocument(&tg.Document{
		ID: 1, Date: date, Size: 1234,
		Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: "a.txt"}},
	})
	name, ext, size := tf.getMediaInfo(doc)
	if name != "a.txt" || ext != ".txt" || size != 1234 {
		t.Errorf("document: got (%q, %q, %d)", name, ext, size)
	}

	photo := &tg.MessageMediaPhoto{}
	photo.SetPhoto(&tg.Photo{
		ID: 5, Date: date,
		Sizes: []tg.PhotoSizeClass{
			&tg.PhotoSize{Type: "s", W: 90, H: 90, Size: 10},
			&tg.PhotoSizeEmpty{Type: "x"},
			&tg.PhotoSize{Type: "y", W: 1280, H: 960, Size: 300},
			&tg.PhotoSize{Type: "m", W: 320, H: 240, Size: 50},
		},
	})
	name, _, size = tf.getMediaInfo(photo)
	if name != "photo5_"+ts+".jpg" || size != 300 {
		t.Errorf("photo: got (%q, %d)", name, size)
	}

	for label, m := range map[string]tg.MessageMediaClass{
		"empty document": func() tg.MessageMediaClass {
			d := &tg.MessageMediaDocument{}
			d.SetDocument(&tg.DocumentEmpty{ID: 1})
			return d
		}(),
		"no document": &tg.MessageMediaDocument{},
		"empty photo": func() tg.MessageMediaClass {
			p := &tg.MessageMediaPhoto{}
			p.SetPhoto(&tg.PhotoEmpty{ID: 1})
			return p
		}(),
		"no photo":    &tg.MessageMediaPhoto{},
		"unsupported": &tg.MessageMediaGeo{},
	} {
		name, ext, size := tf.getMediaInfo(m)
		if name != "" || ext != "" || size != -1 {
			t.Errorf("%s: expected empty info, got (%q, %q, %d)", label, name, ext, size)
		}
	}
}

func TestTelegramFeederOnMessageChat(t *testing.T) {
	tf, inv, ch := tgNewTestFeeder(t, nil)
	date := 1700000000
	tm := time.Unix(int64(date), 0)

	msg := &tg.Message{ID: 11, Message: "hello", Date: date, PeerID: &tg.PeerChat{ChatID: 200}}
	msg.SetFromID(&tg.PeerUser{UserID: 100})
	e := tg.Entities{
		Users: map[int64]*tg.User{100: tgTestUser()},
		Chats: map[int64]*tg.Chat{200: tgTestChat()},
	}

	if err := tf.onMessage(context.Background(), e, 1, msg, false, nil); err != nil {
		t.Fatalf("onMessage returned %s", err)
	}
	m := tgReceive(t, ch)
	if m.GetMessage() != "hello" {
		t.Errorf("main: %v", m.GetMessage())
	}
	tgAssertExtra(t, m, "type", "chat_message")
	tgAssertExtra(t, m, "text", "hello")
	tgAssertExtra(t, m, "msg_edited", "false")
	tgAssertExtra(t, m, "msg_hasmedia", false)
	tgAssertExtra(t, m, "msg_timestamp", date)
	tgAssertExtra(t, m, "msg_date", tm.Format(time.DateOnly))
	tgAssertExtra(t, m, "msg_time", tm.Format(time.TimeOnly))
	tgAssertExtra(t, m, "msg_id", 11)
	tgAssertExtra(t, m, "chat_id", "200")
	tgAssertExtra(t, m, "chat_title", "my chat")
	tgAssertExtra(t, m, "user_id", "100")
	tgAssertExtra(t, m, "user_username", "jdoe")
	tgAssertExtra(t, m, "source_feeder", "telegramfeeder")
	tgAssertExtra(t, m, "rule_name", "tgrule")
	if api, ok := m.GetTarget("_telegram_api").(*tg.Client); !ok || api != tf.api {
		t.Errorf("_telegram_api should be the feeder client")
	}
	if inv.numCalls() != 0 {
		t.Errorf("no RPC expected when entities are known, got %d", inv.numCalls())
	}
}

func TestTelegramFeederOnMessageWithMediaEdited(t *testing.T) {
	tf, _, ch := tgNewTestFeeder(t, nil)

	media := &tg.MessageMediaDocument{}
	media.SetDocument(&tg.Document{
		ID: 1, Size: 77,
		Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: "x.zip"}},
	})
	// Private message: peer is a user, no from_id set.
	msg := &tg.Message{ID: 1, Message: "file", PeerID: &tg.PeerUser{UserID: 1}}
	if err := tf.onMessage(context.Background(), tg.Entities{}, 1, msg, true, media); err != nil {
		t.Fatal(err)
	}
	m := tgReceive(t, ch)
	tgAssertExtra(t, m, "msg_edited", "true")
	tgAssertExtra(t, m, "msg_hasmedia", true)
	tgAssertExtra(t, m, "msg_medianame", "x.zip")
	tgAssertExtra(t, m, "msg_mediaext", ".zip")
	tgAssertExtra(t, m, "msg_mediasize", "77")
	if m.GetTarget("_msg_media") != media {
		t.Errorf("_msg_media should hold the media object")
	}
	if _, ok := m.GetExtra()["chat_id"]; ok {
		t.Error("chat_id should not be set for a non-chat peer")
	}
	if _, ok := m.GetExtra()["user_id"]; ok {
		t.Error("user_id should not be set without from_id")
	}
}

// When the chat / sender are unknown, the feeder asks the server for the
// difference and fills the extras from the returned entities.
func TestTelegramFeederOnMessageRetrievesEntities(t *testing.T) {
	var gotPts int
	tf, inv, ch := tgNewTestFeeder(t, func(req bin.Encoder) (bin.Encoder, error) {
		r, ok := req.(*tg.UpdatesGetDifferenceRequest)
		if !ok {
			return nil, errors.New("unexpected request")
		}
		gotPts = r.Pts
		return &tg.UpdatesDifference{
			Chats: []tg.ChatClass{tgTestChat(), tgTestChannel(), &tg.ChatForbidden{ID: 1}},
			Users: []tg.UserClass{tgTestUser(), &tg.UserEmpty{ID: 2}},
			State: tg.UpdatesState{},
		}, nil
	})

	msg := &tg.Message{ID: 3, Message: "hi", PeerID: &tg.PeerChat{ChatID: 200}}
	msg.SetFromID(&tg.PeerUser{UserID: 100})
	e := tg.Entities{Users: map[int64]*tg.User{}, Chats: map[int64]*tg.Chat{}, Channels: map[int64]*tg.Channel{}}
	if err := tf.onMessage(context.Background(), e, 10, msg, false, nil); err != nil {
		t.Fatal(err)
	}
	m := tgReceive(t, ch)
	tgAssertExtra(t, m, "chat_title", "my chat")
	tgAssertExtra(t, m, "user_firstname", "John")
	if gotPts != 9 {
		t.Errorf("expected difference requested with pts-1=9, got %d", gotPts)
	}
	// One call for the chat; the user is already cached by then.
	if inv.numCalls() != 1 {
		t.Errorf("expected 1 RPC, got %d", inv.numCalls())
	}
	if _, err := tf.getChannelByID(300); err != nil {
		t.Errorf("channel returned by difference should be cached: %s", err)
	}
	if _, err := tf.getUserByID(2); err == nil {
		t.Errorf("empty users must not be cached")
	}
}

func TestTelegramFeederOnMessageRetrieveFails(t *testing.T) {
	tf, inv, ch := tgNewTestFeeder(t, func(req bin.Encoder) (bin.Encoder, error) {
		return nil, errors.New("boom")
	})
	msg := &tg.Message{ID: 3, Message: "hi", PeerID: &tg.PeerChat{ChatID: 200}}
	msg.SetFromID(&tg.PeerUser{UserID: 100})
	e := tg.Entities{Users: map[int64]*tg.User{}, Chats: map[int64]*tg.Chat{}, Channels: map[int64]*tg.Channel{}}
	if err := tf.onMessage(context.Background(), e, 10, msg, false, nil); err != nil {
		t.Fatal(err)
	}
	m := tgReceive(t, ch)
	// The message is still propagated, the text is preserved.
	tgAssertExtra(t, m, "text", "hi")
	if inv.numCalls() != 2 {
		t.Errorf("expected 2 RPCs (chat + user), got %d", inv.numCalls())
	}
}

func TestTelegramFeederOnChannelMessage(t *testing.T) {
	tf, inv, ch := tgNewTestFeeder(t, nil)

	msg := &tg.Message{ID: 21, Message: "news", Date: 1700000000, PeerID: &tg.PeerChannel{ChannelID: 300}}
	msg.SetFromID(&tg.PeerUser{UserID: 100})
	e := tg.Entities{
		Users:    map[int64]*tg.User{100: tgTestUser()},
		Channels: map[int64]*tg.Channel{300: tgTestChannel()},
	}
	if err := tf.onChannelMessage(context.Background(), e, 1, msg, true, nil); err != nil {
		t.Fatal(err)
	}
	m := tgReceive(t, ch)
	tgAssertExtra(t, m, "type", "channel_message")
	tgAssertExtra(t, m, "text", "news")
	tgAssertExtra(t, m, "msg_edited", "true")
	tgAssertExtra(t, m, "msg_hasmedia", false)
	tgAssertExtra(t, m, "msg_id", 21)
	tgAssertExtra(t, m, "chan_id", "300")
	tgAssertExtra(t, m, "chan_title", "my channel")
	tgAssertExtra(t, m, "chan_username", "chanuser")
	tgAssertExtra(t, m, "user_id", "100")
	if inv.numCalls() != 0 {
		t.Errorf("no RPC expected, got %d", inv.numCalls())
	}
}

func TestTelegramFeederOnChannelMessageChatPeer(t *testing.T) {
	tf, _, ch := tgNewTestFeeder(t, nil)

	msg := &tg.Message{ID: 22, Message: "group", PeerID: &tg.PeerChat{ChatID: 200}}
	e := tg.Entities{Chats: map[int64]*tg.Chat{200: tgTestChat()}}

	media := &tg.MessageMediaPhoto{}
	media.SetPhoto(&tg.Photo{ID: 5, Sizes: []tg.PhotoSizeClass{&tg.PhotoSize{Type: "y", W: 10, H: 10, Size: 42}}})

	if err := tf.onChannelMessage(context.Background(), e, 1, msg, false, media); err != nil {
		t.Fatal(err)
	}
	m := tgReceive(t, ch)
	tgAssertExtra(t, m, "chat_id", "200")
	tgAssertExtra(t, m, "msg_mediasize", "42")
	if _, ok := m.GetExtra()["chan_id"]; ok {
		t.Error("chan_id should not be set for a chat peer")
	}
	if m.GetTarget("_msg_media") != media {
		t.Error("_msg_media should hold the media")
	}
}

func TestTelegramFeederOnChannelMessageRetrievesEntities(t *testing.T) {
	tf, inv, ch := tgNewTestFeeder(t, func(req bin.Encoder) (bin.Encoder, error) {
		return &tg.UpdatesDifference{
			Chats: []tg.ChatClass{tgTestChannel(), tgTestChat()},
			Users: []tg.UserClass{tgTestUser()},
		}, nil
	})

	e := tg.Entities{Users: map[int64]*tg.User{}, Chats: map[int64]*tg.Chat{}, Channels: map[int64]*tg.Channel{}}

	msg := &tg.Message{ID: 1, Message: "a", PeerID: &tg.PeerChannel{ChannelID: 300}}
	msg.SetFromID(&tg.PeerUser{UserID: 100})
	if err := tf.onChannelMessage(context.Background(), e, 5, msg, false, nil); err != nil {
		t.Fatal(err)
	}
	m := tgReceive(t, ch)
	tgAssertExtra(t, m, "chan_title", "my channel")
	tgAssertExtra(t, m, "user_lastname", "Doe")
	if inv.numCalls() != 1 {
		t.Errorf("expected 1 RPC, got %d", inv.numCalls())
	}

	// chat peer, unknown to a fresh feeder
	tf2, inv2, ch2 := tgNewTestFeeder(t, func(req bin.Encoder) (bin.Encoder, error) {
		return &tg.UpdatesDifference{Chats: []tg.ChatClass{tgTestChat()}}, nil
	})
	msg2 := &tg.Message{ID: 2, Message: "b", PeerID: &tg.PeerChat{ChatID: 200}}
	e2 := tg.Entities{Users: map[int64]*tg.User{}, Chats: map[int64]*tg.Chat{}, Channels: map[int64]*tg.Channel{}}
	if err := tf2.onChannelMessage(context.Background(), e2, 5, msg2, false, nil); err != nil {
		t.Fatal(err)
	}
	m2 := tgReceive(t, ch2)
	tgAssertExtra(t, m2, "chat_title", "my chat")
	if inv2.numCalls() != 1 {
		t.Errorf("expected 1 RPC, got %d", inv2.numCalls())
	}
}

func TestTelegramFeederRetrieveEntitiesNonDifference(t *testing.T) {
	tf, _, _ := tgNewTestFeeder(t, func(req bin.Encoder) (bin.Encoder, error) {
		return &tg.UpdatesDifferenceEmpty{Date: 1, Seq: 1}, nil
	})
	e := tg.Entities{
		Users:    map[int64]*tg.User{100: tgTestUser()},
		Chats:    map[int64]*tg.Chat{},
		Channels: map[int64]*tg.Channel{},
	}
	tf.retrieveEntities(3, &e)
	// The entities passed in are still stored in the maps.
	if _, err := tf.getUserByID(100); err != nil {
		t.Errorf("user should have been cached: %s", err)
	}
}

func TestTelegramFeederGetDialogs(t *testing.T) {
	tf, _, _ := tgNewTestFeeder(t, func(req bin.Encoder) (bin.Encoder, error) {
		if _, ok := req.(*tg.MessagesGetDialogsRequest); !ok {
			return nil, errors.New("unexpected request")
		}
		return &tg.MessagesDialogs{
			Chats: []tg.ChatClass{tgTestChat(), tgTestChannel(), &tg.ChatEmpty{ID: 9}},
		}, nil
	})
	tf.getDialogs()
	if _, err := tf.getChatByID(200); err != nil {
		t.Errorf("chat should be cached: %s", err)
	}
	if _, err := tf.getChannelByID(300); err != nil {
		t.Errorf("channel should be cached: %s", err)
	}
	if _, err := tf.getChatByID(9); err == nil {
		t.Errorf("empty chat should not be cached")
	}
}

func TestTelegramFeederGetDialogsErrors(t *testing.T) {
	tf, inv, _ := tgNewTestFeeder(t, func(req bin.Encoder) (bin.Encoder, error) {
		return nil, errors.New("boom")
	})
	tf.getDialogs()
	if inv.numCalls() != 1 {
		t.Errorf("expected 1 RPC, got %d", inv.numCalls())
	}

	// A sliced response is not handled: nothing is cached.
	tf2, _, _ := tgNewTestFeeder(t, func(req bin.Encoder) (bin.Encoder, error) {
		return &tg.MessagesDialogsSlice{Count: 1, Chats: []tg.ChatClass{tgTestChat()}}, nil
	})
	tf2.getDialogs()
	if _, err := tf2.getChatByID(200); err == nil {
		t.Errorf("chat from a dialogs slice is not expected to be cached")
	}
}

func TestTelegramFeederStartSessionFolderError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission checks do not apply to root")
	}
	tf, _, _ := tgNewTestFeeder(t, nil)
	ro := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(ro, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0700) })
	tf.sessionFolder = filepath.Join(ro, "sessions")

	tf.Start()
	if tf.IsRunning() {
		t.Errorf("feeder must not be running when the session folder can't be created")
	}
	if tf.api == nil {
		t.Errorf("api should be untouched")
	}
}

func TestTelegramFeederStopAndOnEvent(t *testing.T) {
	tf, _, _ := tgNewTestFeeder(t, nil)

	// Not running: shutdown is ignored.
	tf.OnEvent(&data.Event{Type: "shutdown"})
	if tf.context.Err() != nil {
		t.Error("context should not be cancelled when the feeder is not running")
	}

	tf.isRunning.Store(true)
	tf.OnEvent(&data.Event{Type: "other"})
	if tf.context.Err() != nil || !tf.IsRunning() {
		t.Error("non-shutdown events must be ignored")
	}

	tf.OnEvent(&data.Event{Type: "shutdown"})
	if tf.IsRunning() {
		t.Error("feeder should be stopped after shutdown")
	}
	if tf.context.Err() == nil {
		t.Error("context should be cancelled after shutdown")
	}

	// Stop is idempotent.
	tf.Stop()
	if tf.IsRunning() {
		t.Error("feeder should still be stopped")
	}
}
