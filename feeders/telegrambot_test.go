package feeders

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Matrix86/driplane/data"
	"github.com/asaskevich/EventBus"
	"github.com/go-telegram/bot/models"
)

func TestTelegramBotRegistered(t *testing.T) {
	if _, ok := feederFactories["telegrambotfeeder"]; !ok {
		t.Errorf("telegrambot feeder should be registered as 'telegrambotfeeder'")
	}
}

func TestTelegramBotTokenRequired(t *testing.T) {
	_, err := NewTelegramBotFeeder(map[string]string{})
	if err == nil {
		t.Errorf("expected error when token is missing")
	}
}

func TestTelegramBotMinimalConfig(t *testing.T) {
	feeder, err := NewTelegramBotFeeder(map[string]string{
		"telegrambot.token": "fake-token",
	})
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	tb, ok := feeder.(*TelegramBot)
	if !ok {
		t.Fatal("cannot cast to *TelegramBot")
	}
	if tb.token != "fake-token" {
		t.Errorf("expected token 'fake-token', got '%s'", tb.token)
	}
	if tb.mode != "polling" {
		t.Errorf("expected default mode 'polling', got '%s'", tb.mode)
	}
	if tb.addr != ":3000" {
		t.Errorf("expected default addr ':3000', got '%s'", tb.addr)
	}
}

// newTestTelegramBot builds a feeder wired to a capture channel.
func newTestTelegramBot(t *testing.T, conf map[string]string) (*TelegramBot, chan *data.Message) {
	t.Helper()
	if _, ok := conf["telegrambot.token"]; !ok {
		conf["telegrambot.token"] = "fake-token"
	}
	feeder, err := NewTelegramBotFeeder(conf)
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}
	tb, ok := feeder.(*TelegramBot)
	if !ok {
		t.Fatal("cannot cast to *TelegramBot")
	}
	bus := EventBus.New()
	tb.setBus(bus)
	tb.setName("telegrambotfeeder")
	tb.setID(1)

	ch := make(chan *data.Message, 16)
	bus.Subscribe(tb.GetIdentifier(), func(m *data.Message) { ch <- m })
	return tb, ch
}

var _ = fmt.Sprintf // keep import around as helpers evolve

func TestTelegramBotAllowedUsersParsing(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.allowed_users": "123, @alice , 456,@Bob",
	})
	if !tb.allowedUsers[123] || !tb.allowedUsers[456] {
		t.Errorf("expected numeric IDs 123, 456 in allowedUsers: %v", tb.allowedUsers)
	}
	if !tb.allowedUsernames["alice"] || !tb.allowedUsernames["bob"] {
		t.Errorf("expected usernames 'alice', 'bob' (lowercase): %v", tb.allowedUsernames)
	}
}

func TestTelegramBotAllowedChatsParsing(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.allowed_chats": "-100123, 456",
	})
	if !tb.allowedChats[-100123] || !tb.allowedChats[456] {
		t.Errorf("expected chat IDs -100123, 456: %v", tb.allowedChats)
	}
}

func TestTelegramBotEventsFilter(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.events": "message, command ,  callback_query",
	})
	if len(tb.events) != 3 {
		t.Errorf("expected 3 events enabled, got %d: %v", len(tb.events), tb.events)
	}
	if !tb.events["message"] || !tb.events["command"] || !tb.events["callback_query"] {
		t.Errorf("expected message+command+callback_query, got: %v", tb.events)
	}
	if tb.events["edited_message"] {
		t.Errorf("expected edited_message disabled")
	}
}

func TestTelegramBotCommandsParsing(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.commands": "/start, /help,/status",
	})
	expected := []string{"/start", "/help", "/status"}
	if len(tb.commands) != len(expected) {
		t.Fatalf("expected %d commands, got %d: %v", len(expected), len(tb.commands), tb.commands)
	}
	for i, c := range expected {
		if tb.commands[i] != c {
			t.Errorf("commands[%d]: expected '%s', got '%s'", i, c, tb.commands[i])
		}
	}
}

func TestTelegramBotMalformedAllowedUserSkipped(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.allowed_users": "123,not_a_number,@alice",
	})
	if !tb.allowedUsers[123] {
		t.Errorf("expected 123 parsed: %v", tb.allowedUsers)
	}
	if len(tb.allowedUsers) != 1 {
		t.Errorf("expected 1 numeric ID, got: %v", tb.allowedUsers)
	}
	if !tb.allowedUsernames["alice"] {
		t.Errorf("expected @alice parsed: %v", tb.allowedUsernames)
	}
}

func TestTelegramBotWebhookModeRequiresURL(t *testing.T) {
	_, err := NewTelegramBotFeeder(map[string]string{
		"telegrambot.token": "fake",
		"telegrambot.mode":  "webhook",
	})
	if err == nil {
		t.Errorf("expected error when mode=webhook without webhook_url")
	}
}

func TestTelegramBotInvalidModeRejected(t *testing.T) {
	_, err := NewTelegramBotFeeder(map[string]string{
		"telegrambot.token": "fake",
		"telegrambot.mode":  "gibberish",
	})
	if err == nil {
		t.Errorf("expected error for invalid mode")
	}
}

func TestTelegramBotDetectType(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{})

	cases := []struct {
		name string
		u    *models.Update
		want string
	}{
		{"message", &models.Update{Message: &models.Message{Text: "hi"}}, "message"},
		{"command_slash", &models.Update{Message: &models.Message{Text: "/start"}}, "command"},
		{"command_slash_with_args", &models.Update{Message: &models.Message{Text: "/help me"}}, "command"},
		{"edited_message", &models.Update{EditedMessage: &models.Message{Text: "hi"}}, "edited_message"},
		{"channel_post", &models.Update{ChannelPost: &models.Message{Text: "news"}}, "channel_post"},
		{"edited_channel_post", &models.Update{EditedChannelPost: &models.Message{Text: "news"}}, "edited_channel_post"},
		{"callback_query", &models.Update{CallbackQuery: &models.CallbackQuery{Data: "x"}}, "callback_query"},
		{"chat_member", &models.Update{ChatMember: &models.ChatMemberUpdated{}}, "chat_member"},
		{"my_chat_member", &models.Update{MyChatMember: &models.ChatMemberUpdated{}}, "my_chat_member"},
		{"unknown", &models.Update{}, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tb.detectType(tc.u)
			if got != tc.want {
				t.Errorf("detectType(%s): want '%s', got '%s'", tc.name, tc.want, got)
			}
		})
	}
}

func TestTelegramBotDetectTypeCommandListMismatch(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.commands": "/start",
	})
	got := tb.detectType(&models.Update{Message: &models.Message{Text: "/help"}})
	if got != "message" {
		t.Errorf("when commands list is configured and command not in list, expected 'message', got '%s'", got)
	}
}

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		in       string
		wantCmd  string
		wantArgs string
	}{
		{"/start", "/start", ""},
		{"/start arg1 arg2", "/start", "arg1 arg2"},
		{"/start@mybot", "/start", ""},
		{"/start@mybot arg1 arg2", "/start", "arg1 arg2"},
		{"hello", "hello", ""},
		{"", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			cmd, args := splitCommand(tc.in)
			if cmd != tc.wantCmd || args != tc.wantArgs {
				t.Errorf("splitCommand(%q) = (%q,%q), want (%q,%q)", tc.in, cmd, args, tc.wantCmd, tc.wantArgs)
			}
		})
	}
}

func TestTelegramBotAccessAllowAll(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{})
	if !tb.allowed(42, "alice", 100, models.ChatTypeGroup) {
		t.Errorf("empty allowlists should allow everyone")
	}
}

func TestTelegramBotAccessUserID(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.allowed_users": "42",
	})
	if !tb.allowed(42, "alice", 100, models.ChatTypeGroup) {
		t.Errorf("user 42 should pass")
	}
	if tb.allowed(43, "alice", 100, models.ChatTypeGroup) {
		t.Errorf("user 43 should be blocked")
	}
}

func TestTelegramBotAccessUsername(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.allowed_users": "@alice",
	})
	if !tb.allowed(0, "Alice", 100, models.ChatTypeGroup) {
		t.Errorf("username Alice should match @alice case-insensitively")
	}
	if tb.allowed(0, "bob", 100, models.ChatTypeGroup) {
		t.Errorf("username bob should be blocked")
	}
}

func TestTelegramBotAccessChats(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.allowed_chats": "-100",
	})
	if !tb.allowed(1, "x", -100, models.ChatTypeGroup) {
		t.Errorf("chat -100 should pass")
	}
	if tb.allowed(1, "x", 200, models.ChatTypeGroup) {
		t.Errorf("chat 200 should be blocked")
	}
}

func TestTelegramBotAccessUserAndChatCombined(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.allowed_users": "42",
		"telegrambot.allowed_chats": "-100",
	})
	if !tb.allowed(42, "x", -100, models.ChatTypeGroup) {
		t.Errorf("user 42 in chat -100 should pass")
	}
	if tb.allowed(42, "x", 200, models.ChatTypeGroup) {
		t.Errorf("user 42 in chat 200 should be blocked (chat mismatch)")
	}
	if tb.allowed(43, "x", -100, models.ChatTypeGroup) {
		t.Errorf("user 43 in chat -100 should be blocked (user mismatch)")
	}
}

// Allowed user in private chat must pass even when the private chat ID is not
// in allowed_chats. Private DMs from listed users bypass the chat allowlist.
func TestTelegramBotAccessAllowedUserPrivateChat(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.allowed_users": "42",
		"telegrambot.allowed_chats": "-100",
	})
	if !tb.allowed(42, "x", 999, models.ChatTypePrivate) {
		t.Errorf("allowed user in private chat should pass even if chat not in allowed_chats")
	}
	if tb.allowed(43, "x", 999, models.ChatTypePrivate) {
		t.Errorf("non-listed user in private chat must still be rejected")
	}
}

// Private-chat bypass must NOT trigger when allowed_users is empty (chat list
// is the only filter, so private chat ID still has to be in allowed_chats).
func TestTelegramBotAccessPrivateChatNoUserList(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.allowed_chats": "-100",
	})
	if tb.allowed(42, "x", 999, models.ChatTypePrivate) {
		t.Errorf("private chat ID not in allowed_chats must be rejected when no user list configured")
	}
}

func TestTelegramBotAccessNoUserPresent(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.allowed_users": "42",
		"telegrambot.allowed_chats": "-100",
	})
	if !tb.allowed(0, "", -100, models.ChatTypeChannel) {
		t.Errorf("no-sender event in allowed chat should pass")
	}
	if tb.allowed(0, "", 200, models.ChatTypeChannel) {
		t.Errorf("no-sender event in disallowed chat should be blocked")
	}
}

func TestTelegramBotExtractIdentityMessage(t *testing.T) {
	u := &models.Update{
		Message: &models.Message{
			From: &models.User{ID: 42, Username: "alice"},
			Chat: models.Chat{ID: -100, Type: models.ChatTypeGroup},
		},
	}
	uid, name, cid, ct := extractIdentity(u)
	if uid != 42 || name != "alice" || cid != -100 || ct != models.ChatTypeGroup {
		t.Errorf("message: got (%d,%s,%d,%s), want (42,alice,-100,group)", uid, name, cid, ct)
	}
}

func TestTelegramBotExtractIdentityCallback(t *testing.T) {
	u := &models.Update{
		CallbackQuery: &models.CallbackQuery{
			From: models.User{ID: 7, Username: "bob"},
		},
	}
	uid, name, cid, _ := extractIdentity(u)
	if uid != 7 || name != "bob" || cid != 0 {
		t.Errorf("callback (no message): got (%d,%s,%d), want (7,bob,0)", uid, name, cid)
	}
}

func TestTelegramBotExtractIdentityCallbackWithMessage(t *testing.T) {
	u := &models.Update{
		CallbackQuery: &models.CallbackQuery{
			From: models.User{ID: 7, Username: "bob"},
			Message: models.MaybeInaccessibleMessage{
				Type:    models.MaybeInaccessibleMessageTypeMessage,
				Message: &models.Message{ID: 42, Chat: models.Chat{ID: -100, Type: models.ChatTypeSupergroup}},
			},
		},
	}
	uid, name, cid, ct := extractIdentity(u)
	if uid != 7 || name != "bob" || cid != -100 || ct != models.ChatTypeSupergroup {
		t.Errorf("callback w/ message: got (%d,%s,%d,%s), want (7,bob,-100,supergroup)", uid, name, cid, ct)
	}
}

func TestTelegramBotExtractIdentityCallbackInaccessible(t *testing.T) {
	u := &models.Update{
		CallbackQuery: &models.CallbackQuery{
			From: models.User{ID: 7, Username: "bob"},
			Message: models.MaybeInaccessibleMessage{
				Type:                models.MaybeInaccessibleMessageTypeInaccessibleMessage,
				InaccessibleMessage: &models.InaccessibleMessage{MessageID: 99, Chat: models.Chat{ID: -200, Type: models.ChatTypeGroup}},
			},
		},
	}
	uid, _, cid, ct := extractIdentity(u)
	if uid != 7 || cid != -200 || ct != models.ChatTypeGroup {
		t.Errorf("callback inaccessible: got (%d,%d,%s), want (7,-200,group)", uid, cid, ct)
	}
}

func TestTelegramBotExtractIdentityChannelPost(t *testing.T) {
	u := &models.Update{
		ChannelPost: &models.Message{
			Chat: models.Chat{ID: -200, Type: models.ChatTypeChannel},
		},
	}
	uid, name, cid, ct := extractIdentity(u)
	if uid != 0 || name != "" || cid != -200 || ct != models.ChatTypeChannel {
		t.Errorf("channel post: got (%d,%s,%d,%s), want (0,,-200,channel)", uid, name, cid, ct)
	}
}

func TestTelegramBotExtractIdentityChatMember(t *testing.T) {
	u := &models.Update{
		ChatMember: &models.ChatMemberUpdated{
			From: models.User{ID: 9, Username: "carol"},
			Chat: models.Chat{ID: -300, Type: models.ChatTypeSupergroup},
		},
	}
	uid, name, cid, ct := extractIdentity(u)
	if uid != 9 || name != "carol" || cid != -300 || ct != models.ChatTypeSupergroup {
		t.Errorf("chat_member: got (%d,%s,%d,%s), want (9,carol,-300,supergroup)", uid, name, cid, ct)
	}
}

func TestFillExtraFromUser(t *testing.T) {
	extra := map[string]interface{}{}
	u := &models.User{
		ID: 42, Username: "alice", FirstName: "Alice", LastName: "Smith",
		LanguageCode: "en", IsBot: false, IsPremium: true,
	}
	fillExtraFromUser(extra, u)
	if extra["user_id"] != "42" || extra["user_username"] != "alice" ||
		extra["user_firstname"] != "Alice" || extra["user_lastname"] != "Smith" ||
		extra["user_language"] != "en" || extra["user_isbot"] != "false" ||
		extra["user_ispremium"] != "true" {
		t.Errorf("unexpected extra: %v", extra)
	}
}

func TestFillExtraFromUserNil(t *testing.T) {
	extra := map[string]interface{}{}
	fillExtraFromUser(extra, nil)
	if len(extra) != 0 {
		t.Errorf("expected no keys for nil user: %v", extra)
	}
}

func TestFillExtraFromChat(t *testing.T) {
	extra := map[string]interface{}{}
	c := models.Chat{ID: -100, Type: models.ChatTypeGroup, Title: "Tst", Username: "grp"}
	fillExtraFromChat(extra, c)
	if extra["chat_id"] != "-100" || extra["chat_type"] != "group" ||
		extra["chat_title"] != "Tst" || extra["chat_username"] != "grp" {
		t.Errorf("unexpected extra: %v", extra)
	}
}

func TestFillExtraFromMessageText(t *testing.T) {
	extra := map[string]interface{}{}
	m := &models.Message{ID: 7, Date: 1700000000, Text: "hello"}
	fillExtraFromMessage(extra, m, false)
	if extra["msg_id"] != "7" || extra["msg_timestamp"] != "1700000000" ||
		extra["text"] != "hello" || extra["msg_edited"] != "false" ||
		extra["msg_hasmedia"] != "false" {
		t.Errorf("unexpected extra: %v", extra)
	}
}

func TestFillExtraFromMessagePhoto(t *testing.T) {
	extra := map[string]interface{}{}
	m := &models.Message{
		ID: 8, Date: 1700000001,
		Photo: []models.PhotoSize{
			{FileID: "small", FileUniqueID: "us", Width: 90, Height: 90, FileSize: 100},
			{FileID: "big", FileUniqueID: "ub", Width: 800, Height: 600, FileSize: 5000},
		},
		Caption: "nice pic",
	}
	fillExtraFromMessage(extra, m, false)
	if extra["msg_hasmedia"] != "true" {
		t.Errorf("expected msg_hasmedia true: %v", extra)
	}
	if extra["msg_mediatype"] != "photo" {
		t.Errorf("expected msg_mediatype photo, got %v", extra["msg_mediatype"])
	}
	if extra["msg_file_id"] != "big" {
		t.Errorf("expected largest photo FileID 'big', got %v", extra["msg_file_id"])
	}
	if extra["msg_mediasize"] != "5000" {
		t.Errorf("expected size 5000, got %v", extra["msg_mediasize"])
	}
	if extra["msg_caption"] != "nice pic" {
		t.Errorf("expected caption, got %v", extra["msg_caption"])
	}
}

func TestFillExtraFromMessageDocument(t *testing.T) {
	extra := map[string]interface{}{}
	m := &models.Message{
		ID: 9, Date: 1700000002,
		Document: &models.Document{
			FileID: "doc1", FileUniqueID: "udoc1",
			FileName: "report.pdf", MimeType: "application/pdf", FileSize: 2048,
		},
	}
	fillExtraFromMessage(extra, m, true)
	if extra["msg_edited"] != "true" {
		t.Errorf("expected msg_edited true")
	}
	if extra["msg_mediatype"] != "document" ||
		extra["msg_medianame"] != "report.pdf" ||
		extra["msg_mediaext"] != ".pdf" ||
		extra["msg_mediasize"] != "2048" {
		t.Errorf("unexpected doc extras: %v", extra)
	}
}

func TestOnUpdatePropagatesMessage(t *testing.T) {
	tb, ch := newTestTelegramBot(t, map[string]string{})
	tb.onUpdate(context.Background(), nil, &models.Update{
		ID: 1,
		Message: &models.Message{
			ID: 10, Date: 1700000000, Text: "hi",
			From: &models.User{ID: 42, Username: "alice"},
			Chat: models.Chat{ID: -100, Type: models.ChatTypeGroup},
		},
	})
	select {
	case msg := <-ch:
		if msg.GetMessage() != "hi" {
			t.Errorf("expected main 'hi', got %v", msg.GetMessage())
		}
		x := msg.GetExtra()
		if x["type"] != "message" {
			t.Errorf("expected type=message, got %v", x["type"])
		}
		if x["user_id"] != "42" || x["chat_id"] != "-100" {
			t.Errorf("missing identity keys: %v", x)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for propagated message")
	}
}

func TestOnUpdatePropagatesCommand(t *testing.T) {
	tb, ch := newTestTelegramBot(t, map[string]string{
		"telegrambot.commands": "/start",
	})
	tb.onUpdate(context.Background(), nil, &models.Update{
		Message: &models.Message{
			ID: 11, Date: 1700000000, Text: "/start hello world",
			From: &models.User{ID: 1, Username: "u"},
			Chat: models.Chat{ID: 1, Type: models.ChatTypePrivate},
		},
	})
	select {
	case msg := <-ch:
		x := msg.GetExtra()
		if x["type"] != "command" {
			t.Errorf("expected type=command, got %v", x["type"])
		}
		if x["command"] != "/start" {
			t.Errorf("expected command=/start, got %v", x["command"])
		}
		if x["command_args"] != "hello world" {
			t.Errorf("expected command_args='hello world', got %v", x["command_args"])
		}
	case <-time.After(time.Second):
		t.Fatal("timed out")
	}
}

func TestOnUpdateDropsDisabledEvent(t *testing.T) {
	tb, ch := newTestTelegramBot(t, map[string]string{
		"telegrambot.events": "command",
	})
	tb.onUpdate(context.Background(), nil, &models.Update{
		Message: &models.Message{
			Text: "hello",
			From: &models.User{ID: 1, Username: "u"},
			Chat: models.Chat{ID: 1},
		},
	})
	select {
	case msg := <-ch:
		t.Errorf("expected no propagation, got: %v", msg.GetExtra())
	case <-time.After(100 * time.Millisecond):
	}
}

func TestOnUpdateDropsDisallowedUser(t *testing.T) {
	tb, ch := newTestTelegramBot(t, map[string]string{
		"telegrambot.allowed_users": "999",
	})
	tb.onUpdate(context.Background(), nil, &models.Update{
		Message: &models.Message{
			Text: "hello",
			From: &models.User{ID: 1, Username: "u"},
			Chat: models.Chat{ID: 1},
		},
	})
	select {
	case msg := <-ch:
		t.Errorf("expected drop, got: %v", msg.GetExtra())
	case <-time.After(100 * time.Millisecond):
	}
}

func TestOnUpdatePropagatesCallbackQuery(t *testing.T) {
	tb, ch := newTestTelegramBot(t, map[string]string{})
	tb.onUpdate(context.Background(), nil, &models.Update{
		CallbackQuery: &models.CallbackQuery{
			ID:           "cbq1",
			From:         models.User{ID: 5, Username: "dave"},
			Data:         "action:yes",
			ChatInstance: "instx",
		},
	})
	select {
	case msg := <-ch:
		x := msg.GetExtra()
		if x["type"] != "callback_query" {
			t.Errorf("expected type=callback_query, got %v", x["type"])
		}
		if msg.GetMessage() != "action:yes" {
			t.Errorf("expected main 'action:yes', got %v", msg.GetMessage())
		}
		if x["callback_id"] != "cbq1" {
			t.Errorf("expected callback_id cbq1, got %v", x["callback_id"])
		}
	case <-time.After(time.Second):
		t.Fatal("timed out")
	}
}

func TestTelegramBotStartPollingWithInvalidToken(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.token": "definitely-not-a-real-token",
	})
	tb.Start()
	time.Sleep(50 * time.Millisecond)
	tb.Stop()
}

// ---------------------------------------------------------------------------
// Fake Telegram Bot API.
//
// TelegramBot.Start() builds its own *bot.Bot with the default server URL
// (https://api.telegram.org), so there is no injection point for a test
// server. Instead, init() patches http.DefaultTransport (which the bot client
// uses) so that dials to api.telegram.org:443 reach a local TLS httptest
// server whose self-signed certificate for api.telegram.org is added to the
// trusted roots. Other hosts are untouched. init() runs before any test
// goroutine exists, so the patch is race-free.
// ---------------------------------------------------------------------------

type xtTgCall struct {
	token  string
	method string
	form   map[string]string
}

type xtTgFakeAPI struct {
	mu      sync.Mutex
	calls   []xtTgCall
	updates map[string][]string // token -> pending raw update JSON for getUpdates
}

var (
	xtTgAPI     = &xtTgFakeAPI{updates: map[string][]string{}}
	xtTgCounter int64
)

// xtTgToken returns a unique token with the given prefix so that call records
// do not leak between tests or -count iterations.
func xtTgToken(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, atomic.AddInt64(&xtTgCounter, 1))
}

func init() {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "api.telegram.org"},
		DNSNames:              []string{"api.telegram.org"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		panic(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		panic(err)
	}

	srv := httptest.NewUnstartedServer(xtTgAPI)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}}}
	srv.StartTLS()
	local := srv.Listener.Addr().String()

	tr := http.DefaultTransport.(*http.Transport)
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "api.telegram.org:443" {
			addr = local
		}
		return dial(ctx, network, addr)
	}
	// Trust only the fake API certificate. Do not call x509.SystemCertPool()
	// here: it loads the process-wide roots once, which would happen before the
	// IMAP tests point SSL_CERT_FILE at their own test CA. Tests must not reach
	// real HTTPS hosts anyway.
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{}
	}
	tr.TLSClientConfig.RootCAs = pool
}

func (a *xtTgFakeAPI) callsFor(token, method string) []xtTgCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []xtTgCall
	for _, c := range a.calls {
		if c.token == token && c.method == method {
			out = append(out, c)
		}
	}
	return out
}

func (a *xtTgFakeAPI) queueUpdate(token, raw string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.updates[token] = append(a.updates[token], raw)
}

func (a *xtTgFakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Path: /bot<token>/<method>
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/bot"), "/", 2)
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	token, method := parts[0], parts[1]
	form := map[string]string{}
	if err := r.ParseMultipartForm(1 << 20); err == nil {
		for k, v := range r.MultipartForm.Value {
			form[k] = v[0]
		}
	}
	a.mu.Lock()
	a.calls = append(a.calls, xtTgCall{token: token, method: method, form: form})
	a.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	fail := func(code int, desc string) {
		w.WriteHeader(code)
		fmt.Fprintf(w, `{"ok":false,"error_code":%d,"description":%q}`, code, desc)
	}
	if !strings.HasPrefix(token, "xt-") {
		fail(http.StatusUnauthorized, "Unauthorized")
		return
	}
	switch method {
	case "getMe":
		io.WriteString(w, `{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"xt","username":"xt_bot"}}`)
	case "getUpdates":
		a.mu.Lock()
		pending := a.updates[token]
		delete(a.updates, token)
		a.mu.Unlock()
		if len(pending) == 0 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
		fmt.Fprintf(w, `{"ok":true,"result":[%s]}`, strings.Join(pending, ","))
	case "setWebhook":
		if strings.HasPrefix(token, "xt-badhook") {
			fail(http.StatusBadRequest, "bad webhook: HTTPS url must be provided")
			return
		}
		io.WriteString(w, `{"ok":true,"result":true}`)
	case "deleteWebhook":
		if strings.HasPrefix(token, "xt-baddel") {
			fail(http.StatusBadRequest, "cannot delete")
			return
		}
		io.WriteString(w, `{"ok":true,"result":true}`)
	default:
		fail(http.StatusNotFound, "method not found")
	}
}

// xtFreeAddr returns a currently free 127.0.0.1 TCP address.
func xtFreeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

func xtWaitMsg(t *testing.T, ch chan *data.Message) *data.Message {
	t.Helper()
	select {
	case m := <-ch:
		return m
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for propagated message")
	}
	return nil
}

func xtNoMsg(t *testing.T, ch chan *data.Message) {
	t.Helper()
	select {
	case m := <-ch:
		t.Fatalf("unexpected propagated message: %v", m.GetExtra())
	case <-time.After(50 * time.Millisecond):
	}
}

func TestTelegramBotConstructorAllOptions(t *testing.T) {
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.mode":                   " WebHook ",
		"telegrambot.addr":                   "127.0.0.1:9999",
		"telegrambot.webhook_url":            "https://example.invalid/hook",
		"telegrambot.webhook_secret":         "s3cr3t",
		"telegrambot.delete_webhook_on_stop": "true",
		"telegrambot.debug":                  "true",
		"telegrambot.allowed_chats":          "1, ,bad,2",
		"telegrambot.events":                 "message,,bogus",
		"telegrambot.commands":               "/a,, /b",
		"telegrambot.allowed_users":          "1,,@x",
	})
	if tb.mode != "webhook" || tb.addr != "127.0.0.1:9999" || tb.webhookURL != "https://example.invalid/hook" ||
		tb.webhookSecret != "s3cr3t" || !tb.deleteWebhook || !tb.debug {
		t.Fatalf("options not applied: %+v", tb)
	}
	if len(tb.allowedChats) != 2 || !tb.allowedChats[1] || !tb.allowedChats[2] {
		t.Errorf("allowedChats: %v", tb.allowedChats)
	}
	if len(tb.events) != 1 || !tb.events["message"] {
		t.Errorf("events: %v", tb.events)
	}
	if len(tb.commands) != 2 || tb.commands[0] != "/a" || tb.commands[1] != "/b" {
		t.Errorf("commands: %v", tb.commands)
	}
	if len(tb.allowedUsers) != 1 || !tb.allowedUsernames["x"] {
		t.Errorf("allowed users: %v %v", tb.allowedUsers, tb.allowedUsernames)
	}

	// Empty addr keeps the default; non-"true" booleans stay false.
	tb, _ = newTestTelegramBot(t, map[string]string{
		"telegrambot.addr":                   "",
		"telegrambot.debug":                  "yes",
		"telegrambot.delete_webhook_on_stop": "1",
	})
	if tb.addr != ":3000" || tb.debug || tb.deleteWebhook {
		t.Errorf("defaults not kept: addr=%q debug=%v delete=%v", tb.addr, tb.debug, tb.deleteWebhook)
	}
}

func TestTelegramBotStartUnauthorized(t *testing.T) {
	tok := xtTgToken("nope-unauthorized")
	tb, _ := newTestTelegramBot(t, map[string]string{"telegrambot.token": tok})
	tb.Start()
	if tb.IsRunning() {
		t.Fatalf("feeder must not be running when getMe fails")
	}
	if tb.bot != nil {
		t.Fatalf("bot must not be set when bot.New fails")
	}
	if n := len(xtTgAPI.callsFor(tok, "getMe")); n != 1 {
		t.Fatalf("expected 1 getMe call, got %d", n)
	}
	tb.Stop() // no-op when not running
}

func TestTelegramBotStartPollingDeliversUpdates(t *testing.T) {
	token := xtTgToken("xt-poll")
	xtTgAPI.queueUpdate(token, `{"update_id":500,"message":{"message_id":3,"date":1700000000,"text":"/start@xt_bot go",
		"from":{"id":42,"is_bot":false,"first_name":"A","username":"alice"},"chat":{"id":42,"type":"private"}}}`)
	tb, ch := newTestTelegramBot(t, map[string]string{"telegrambot.token": token, "telegrambot.debug": "true"})
	tb.Start()
	defer tb.Stop()
	if !tb.IsRunning() {
		t.Fatalf("feeder should be running")
	}
	m := xtWaitMsg(t, ch)
	x := m.GetExtra()
	if x["type"] != "command" || x["command"] != "/start" || x["command_args"] != "go" || x["update_id"] != "500" {
		t.Fatalf("unexpected extras: %v", x)
	}
	if m.GetTarget("_telegrambot_api") != tb.bot || tb.bot == nil {
		t.Fatalf("_telegrambot_api must carry the feeder's bot")
	}
	if len(xtTgAPI.callsFor(token, "getMe")) != 1 {
		t.Fatalf("expected getMe call")
	}

	tb.OnEvent(&data.Event{Type: "other"})
	if !tb.IsRunning() {
		t.Fatalf("non-shutdown event must not stop the feeder")
	}
	tb.OnEvent(&data.Event{Type: "shutdown"})
	if tb.IsRunning() {
		t.Fatalf("shutdown event must stop the feeder")
	}
	if tb.ctx.Err() == nil {
		t.Fatalf("context must be cancelled after Stop")
	}
}

func TestTelegramBotStartWebhook(t *testing.T) {
	token := xtTgToken("xt-hook")
	addr := xtFreeAddr(t)
	tb, ch := newTestTelegramBot(t, map[string]string{
		"telegrambot.token":                  token,
		"telegrambot.mode":                   "webhook",
		"telegrambot.addr":                   addr,
		"telegrambot.webhook_url":            "https://example.invalid/tg/hook",
		"telegrambot.webhook_secret":         "s3cr3t",
		"telegrambot.delete_webhook_on_stop": "true",
	})
	tb.Start()
	if !tb.IsRunning() {
		t.Fatalf("feeder should be running")
	}
	calls := xtTgAPI.callsFor(token, "setWebhook")
	if len(calls) != 1 {
		t.Fatalf("expected one setWebhook call, got %d", len(calls))
	}
	if calls[0].form["url"] != "https://example.invalid/tg/hook" || calls[0].form["secret_token"] != "s3cr3t" {
		t.Fatalf("setWebhook params: %v", calls[0].form)
	}

	post := func(secret, body string) error {
		req, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/tg/hook", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if secret != "" {
			req.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("status %d", resp.StatusCode)
		}
		return nil
	}
	update := `{"update_id":7,"channel_post":{"message_id":1,"date":1700000000,"text":"news","chat":{"id":-100,"type":"channel","title":"C"}}}`

	// Wait for the webhook HTTP server to come up.
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := post("wrong-secret", update)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("webhook server never came up: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The update with the wrong secret must be dropped.
	xtNoMsg(t, ch)

	if err := post("s3cr3t", update); err != nil {
		t.Fatalf("post: %v", err)
	}
	m := xtWaitMsg(t, ch)
	if m.GetMessage() != "news" || m.GetExtra()["type"] != "channel_post" || m.GetExtra()["chat_title"] != "C" {
		t.Fatalf("unexpected message: %v / %v", m.GetMessage(), m.GetExtra())
	}

	tb.Stop()
	if tb.IsRunning() {
		t.Fatalf("feeder should be stopped")
	}
	if n := len(xtTgAPI.callsFor(token, "deleteWebhook")); n != 1 {
		t.Fatalf("expected one deleteWebhook call, got %d", n)
	}
	if err := post("s3cr3t", update); err == nil {
		t.Fatalf("webhook server should be shut down")
	}
	tb.Stop() // second Stop is a no-op
	if n := len(xtTgAPI.callsFor(token, "deleteWebhook")); n != 1 {
		t.Fatalf("second Stop must not call deleteWebhook again, got %d", n)
	}
}

func TestTelegramBotStartWebhookSetWebhookFails(t *testing.T) {
	token := xtTgToken("xt-badhook")
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.token":       token,
		"telegrambot.mode":        "webhook",
		"telegrambot.addr":        xtFreeAddr(t),
		"telegrambot.webhook_url": "https://example.invalid/hook",
	})
	tb.Start()
	defer func() {
		if tb.cancel != nil {
			tb.cancel()
		}
	}()
	if tb.IsRunning() {
		t.Fatalf("feeder must not be running when setWebhook fails")
	}
	if tb.server != nil {
		t.Fatalf("HTTP server must not be created when setWebhook fails")
	}
	if len(xtTgAPI.callsFor(token, "setWebhook")) != 1 {
		t.Fatalf("expected one setWebhook call")
	}
}

func TestTelegramBotWebhookRootPathListenErrorDeleteError(t *testing.T) {
	token := xtTgToken("xt-baddel")
	// Occupy the address so ListenAndServe fails in the background.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	tb, _ := newTestTelegramBot(t, map[string]string{
		"telegrambot.token":                  token,
		"telegrambot.mode":                   "webhook",
		"telegrambot.addr":                   l.Addr().String(),
		"telegrambot.webhook_url":            "https://example.invalid",
		"telegrambot.delete_webhook_on_stop": "true",
	})
	tb.Start()
	if !tb.IsRunning() {
		t.Fatalf("feeder should be marked running")
	}
	if tb.server == nil || tb.server.Addr != l.Addr().String() {
		t.Fatalf("server not configured: %+v", tb.server)
	}
	// Give the background ListenAndServe a moment to fail.
	time.Sleep(20 * time.Millisecond)
	tb.Stop()
	if n := len(xtTgAPI.callsFor(token, "deleteWebhook")); n != 1 {
		t.Fatalf("expected one deleteWebhook call, got %d", n)
	}
}

func TestTelegramBotOnUpdateRecoversPanic(t *testing.T) {
	// No bus configured: Propagate panics and onUpdate must recover.
	f, err := NewTelegramBotFeeder(map[string]string{"telegrambot.token": "x"})
	if err != nil {
		t.Fatal(err)
	}
	tb := f.(*TelegramBot)
	tb.onUpdate(context.Background(), nil, &models.Update{Message: &models.Message{Text: "hi"}})
	// Update with no payload is ignored.
	tb.onUpdate(context.Background(), nil, &models.Update{ID: 1})
}

func xtUpdate(t *testing.T, raw string) *models.Update {
	t.Helper()
	u := &models.Update{}
	if err := json.Unmarshal([]byte(raw), u); err != nil {
		t.Fatalf("unmarshal update: %v", err)
	}
	return u
}

func TestTelegramBotOnUpdateEditedMessages(t *testing.T) {
	tb, ch := newTestTelegramBot(t, map[string]string{})

	tb.onUpdate(context.Background(), nil, xtUpdate(t, `{"update_id":1,"edited_message":{"message_id":5,"date":1700000000,"edit_date":1700000100,
		"caption":"cap","from":{"id":9,"is_bot":false,"first_name":"E","username":"ed"},"chat":{"id":9,"type":"private"}}}`))
	x := xtWaitMsg(t, ch)
	if x.GetMessage() != "cap" {
		t.Errorf("main should fall back to caption, got %v", x.GetMessage())
	}
	e := x.GetExtra()
	if e["type"] != "edited_message" || e["msg_edited"] != "true" || e["msg_edit_date"] != "1700000100" || e["user_username"] != "ed" || e["msg_caption"] != "cap" {
		t.Errorf("edited_message extras: %v", e)
	}

	// edit_date absent -> no msg_edit_date key.
	tb.onUpdate(context.Background(), nil, xtUpdate(t, `{"update_id":2,"edited_message":{"message_id":5,"date":1,"text":"t","chat":{"id":9,"type":"private"}}}`))
	if _, ok := xtWaitMsg(t, ch).GetExtra()["msg_edit_date"]; ok {
		t.Errorf("msg_edit_date must be absent when edit_date is 0")
	}

	tb.onUpdate(context.Background(), nil, xtUpdate(t, `{"update_id":3,"edited_channel_post":{"message_id":6,"date":1,"edit_date":2,"text":"upd",
		"sender_chat":{"id":-100,"type":"channel"},"chat":{"id":-100,"type":"channel","title":"News"}}}`))
	m := xtWaitMsg(t, ch)
	e = m.GetExtra()
	if m.GetMessage() != "upd" || e["type"] != "edited_channel_post" || e["msg_edit_date"] != "2" || e["chat_title"] != "News" || e["msg_edited"] != "true" {
		t.Errorf("edited_channel_post extras: %v", e)
	}
	if _, ok := e["user_id"]; ok {
		t.Errorf("channel post without from must not set user_id")
	}

	tb.onUpdate(context.Background(), nil, xtUpdate(t, `{"update_id":4,"edited_channel_post":{"message_id":6,"date":1,"text":"upd","chat":{"id":-100,"type":"channel"}}}`))
	if _, ok := xtWaitMsg(t, ch).GetExtra()["msg_edit_date"]; ok {
		t.Errorf("msg_edit_date must be absent when edit_date is 0")
	}
}

func TestTelegramBotExtractIdentityEdited(t *testing.T) {
	u := xtUpdate(t, `{"edited_message":{"message_id":1,"date":1,"from":{"id":3,"is_bot":false,"first_name":"x","username":"u3"},"chat":{"id":4,"type":"group"}}}`)
	uid, name, cid, ct := extractIdentity(u)
	if uid != 3 || name != "u3" || cid != 4 || ct != models.ChatTypeGroup {
		t.Errorf("edited_message identity: %d %s %d %s", uid, name, cid, ct)
	}
	u = xtUpdate(t, `{"edited_channel_post":{"message_id":1,"date":1,"chat":{"id":-5,"type":"channel"}}}`)
	uid, name, cid, ct = extractIdentity(u)
	if uid != 0 || name != "" || cid != -5 || ct != models.ChatTypeChannel {
		t.Errorf("edited_channel_post identity: %d %s %d %s", uid, name, cid, ct)
	}
	u = xtUpdate(t, `{"my_chat_member":{"chat":{"id":-6,"type":"supergroup"},"from":{"id":8,"is_bot":false,"first_name":"x","username":"u8"},"date":1,
		"old_chat_member":{"status":"left","user":{"id":1,"is_bot":true,"first_name":"b"}},"new_chat_member":{"status":"member","user":{"id":1,"is_bot":true,"first_name":"b"}}}}`)
	uid, name, cid, ct = extractIdentity(u)
	if uid != 8 || name != "u8" || cid != -6 || ct != models.ChatTypeSupergroup {
		t.Errorf("my_chat_member identity: %d %s %d %s", uid, name, cid, ct)
	}
	uid, name, cid, ct = extractIdentity(&models.Update{})
	if uid != 0 || name != "" || cid != 0 || ct != "" {
		t.Errorf("empty update identity: %d %s %d %s", uid, name, cid, ct)
	}
}

func TestTelegramBotCallbackChatNil(t *testing.T) {
	if c, id := callbackChat(nil); c != nil || id != 0 {
		t.Errorf("callbackChat(nil) = %v,%d", c, id)
	}
	// Declared type without the matching payload.
	cq := &models.CallbackQuery{Message: models.MaybeInaccessibleMessage{Type: models.MaybeInaccessibleMessageTypeMessage}}
	if c, _ := callbackChat(cq); c != nil {
		t.Errorf("expected nil chat when Message is nil")
	}
	cq = &models.CallbackQuery{Message: models.MaybeInaccessibleMessage{Type: models.MaybeInaccessibleMessageTypeInaccessibleMessage}}
	if c, _ := callbackChat(cq); c != nil {
		t.Errorf("expected nil chat when InaccessibleMessage is nil")
	}
}

func TestTelegramBotOnUpdateCallbackWithMessage(t *testing.T) {
	tb, ch := newTestTelegramBot(t, map[string]string{})
	tb.onUpdate(context.Background(), nil, &models.Update{
		CallbackQuery: &models.CallbackQuery{
			ID: "cb", From: models.User{ID: 5, Username: "d"}, Data: "yes",
			Message: models.MaybeInaccessibleMessage{
				Type:    models.MaybeInaccessibleMessageTypeMessage,
				Message: &models.Message{ID: 77, Chat: models.Chat{ID: -9, Type: models.ChatTypeGroup, Title: "G"}},
			},
		},
	})
	e := xtWaitMsg(t, ch).GetExtra()
	if e["chat_id"] != "-9" || e["msg_id"] != "77" || e["chat_title"] != "G" || e["callback_data"] != "yes" {
		t.Errorf("callback extras: %v", e)
	}
}

func TestTelegramBotFillExtraForwardOrigins(t *testing.T) {
	cases := []struct {
		name string
		fo   *models.MessageOrigin
		key  string
		want string
	}{
		{"user", &models.MessageOrigin{MessageOriginUser: &models.MessageOriginUser{SenderUser: models.User{ID: 11}}}, "msg_forward_from", "11"},
		{"chat", &models.MessageOrigin{MessageOriginChat: &models.MessageOriginChat{SenderChat: models.Chat{ID: -12}}}, "msg_forward_from_chat", "-12"},
		{"channel", &models.MessageOrigin{MessageOriginChannel: &models.MessageOriginChannel{Chat: models.Chat{ID: -13}}}, "msg_forward_from_chat", "-13"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			extra := map[string]interface{}{}
			fillExtraFromMessage(extra, &models.Message{ID: 1, ForwardOrigin: tc.fo, ReplyToMessage: &models.Message{ID: 99}}, false)
			if extra[tc.key] != tc.want {
				t.Errorf("%s: got %v want %s", tc.key, extra[tc.key], tc.want)
			}
			if extra["msg_reply_to_id"] != "99" {
				t.Errorf("msg_reply_to_id: %v", extra["msg_reply_to_id"])
			}
		})
	}
	// Hidden user origin sets no forward keys.
	extra := map[string]interface{}{}
	fillExtraFromMessage(extra, &models.Message{ForwardOrigin: &models.MessageOrigin{MessageOriginHiddenUser: &models.MessageOriginHiddenUser{}}}, false)
	if _, ok := extra["msg_forward_from"]; ok {
		t.Errorf("hidden user must not set msg_forward_from")
	}
	if _, ok := extra["msg_forward_from_chat"]; ok {
		t.Errorf("hidden user must not set msg_forward_from_chat")
	}
}

func TestTelegramBotMediaInfoKinds(t *testing.T) {
	type want struct {
		kind, fileID, uid, name, ext string
		size                         int64
	}
	cases := []struct {
		name string
		m    *models.Message
		w    want
	}{
		{"document without name", &models.Message{Document: &models.Document{FileID: "d", FileUniqueID: "ud", FileSize: 3}},
			want{"document", "d", "ud", "doc_ud", "", 3}},
		{"video", &models.Message{Video: &models.Video{FileID: "v", FileUniqueID: "uv", FileSize: 4}},
			want{"video", "v", "uv", "video_uv.mp4", ".mp4", 4}},
		{"audio named", &models.Message{Audio: &models.Audio{FileID: "a", FileUniqueID: "ua", FileName: "song.flac", FileSize: 5}},
			want{"audio", "a", "ua", "song.flac", ".flac", 5}},
		{"audio unnamed", &models.Message{Audio: &models.Audio{FileID: "a", FileUniqueID: "ua"}},
			want{"audio", "a", "ua", "audio_ua.mp3", ".mp3", 0}},
		{"voice", &models.Message{Voice: &models.Voice{FileID: "vo", FileUniqueID: "uvo", FileSize: 6}},
			want{"voice", "vo", "uvo", "voice_uvo.ogg", ".ogg", 6}},
		{"animation named", &models.Message{Animation: &models.Animation{FileID: "an", FileUniqueID: "uan", FileName: "x.gif", FileSize: 7}},
			want{"animation", "an", "uan", "x.gif", ".gif", 7}},
		{"animation unnamed", &models.Message{Animation: &models.Animation{FileID: "an", FileUniqueID: "uan"}},
			want{"animation", "an", "uan", "animation_uan.mp4", ".mp4", 0}},
		{"sticker", &models.Message{Sticker: &models.Sticker{FileID: "s", FileUniqueID: "us", FileSize: 8}},
			want{"sticker", "s", "us", "sticker_us.webp", ".webp", 8}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			has, kind, fid, uid, name, ext, size := mediaInfo(tc.m)
			got := want{kind, fid, uid, name, ext, size}
			if !has || got != tc.w {
				t.Errorf("got %v %+v want %+v", has, got, tc.w)
			}
		})
	}
	if has, _, _, _, _, _, _ := mediaInfo(&models.Message{Text: "x"}); has {
		t.Errorf("plain text must report no media")
	}
}

func TestTelegramBotOnUpdateChatMembers(t *testing.T) {
	tb, ch := newTestTelegramBot(t, map[string]string{})

	// chat_member: new member identity comes from the new member.
	tb.onUpdate(context.Background(), nil, xtUpdate(t, `{"update_id":10,"chat_member":{"chat":{"id":-1,"type":"supergroup","title":"G"},
		"from":{"id":2,"is_bot":false,"first_name":"admin","username":"adm"},"date":1,
		"old_chat_member":{"status":"left","user":{"id":30,"is_bot":false,"first_name":"n","username":"newbie"}},
		"new_chat_member":{"status":"member","user":{"id":30,"is_bot":false,"first_name":"n","username":"newbie"}}}}`))
	m := xtWaitMsg(t, ch)
	e := m.GetExtra()
	if m.GetMessage() != "" || e["type"] != "chat_member" || e["member_old_status"] != "left" || e["member_new_status"] != "member" ||
		e["member_user_id"] != "30" || e["member_user_username"] != "newbie" || e["user_username"] != "adm" || e["chat_id"] != "-1" {
		t.Errorf("chat_member extras: %v", e)
	}

	// my_chat_member: new member has no identity variant, fall back to old.
	tb.onUpdate(context.Background(), nil, &models.Update{MyChatMember: &models.ChatMemberUpdated{
		Chat:          models.Chat{ID: -2, Type: models.ChatTypeGroup},
		From:          models.User{ID: 3},
		OldChatMember: models.ChatMember{Type: models.ChatMemberTypeAdministrator, Administrator: &models.ChatMemberAdministrator{User: models.User{ID: 40, Username: "bot"}}},
		NewChatMember: models.ChatMember{Type: models.ChatMemberTypeBanned},
	}})
	e = xtWaitMsg(t, ch).GetExtra()
	if e["type"] != "my_chat_member" || e["member_old_status"] != "administrator" || e["member_new_status"] != "kicked" ||
		e["member_user_id"] != "40" || e["member_user_username"] != "bot" {
		t.Errorf("my_chat_member extras: %v", e)
	}
}

func TestTelegramBotChatMemberIdentity(t *testing.T) {
	u := &models.User{ID: 1, Username: "u"}
	cases := []struct {
		name string
		cm   models.ChatMember
		id   int64
	}{
		{"owner", models.ChatMember{Owner: &models.ChatMemberOwner{User: u}}, 1},
		{"owner nil user", models.ChatMember{Owner: &models.ChatMemberOwner{}}, 0},
		{"administrator", models.ChatMember{Administrator: &models.ChatMemberAdministrator{User: *u}}, 1},
		{"member", models.ChatMember{Member: &models.ChatMemberMember{User: u}}, 1},
		{"restricted", models.ChatMember{Restricted: &models.ChatMemberRestricted{User: u}}, 1},
		{"left", models.ChatMember{Left: &models.ChatMemberLeft{User: u}}, 1},
		{"banned", models.ChatMember{Banned: &models.ChatMemberBanned{User: u}}, 1},
		{"empty", models.ChatMember{}, 0},
	}
	for _, tc := range cases {
		id, name := chatMemberIdentity(tc.cm)
		if id != tc.id || (tc.id != 0 && name != "u") || (tc.id == 0 && name != "") {
			t.Errorf("%s: got (%d,%q)", tc.name, id, name)
		}
	}
}
