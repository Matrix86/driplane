package feeders

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/Matrix86/driplane/data"
	"github.com/asaskevich/EventBus"
	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
)

func TestSlackFeederRegistered(t *testing.T) {
	if _, ok := feederFactories["slackfeeder"]; !ok {
		t.Errorf("slack feeder should be registered as 'slackfeeder'")
	}
}

func TestNewSlackFeederDefaults(t *testing.T) {
	f, err := NewSlackFeeder(map[string]string{})
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	s := f.(*Slack)
	if s.addr != ":3000" || s.port != 3000 {
		t.Errorf("wrong default addr/port: %s %d", s.addr, s.port)
	}
	if !s.ignoreBot {
		t.Errorf("ignoreBot should default to true")
	}
	if s.enableLocalTunnel || s.socketModeEnabled || s.debug {
		t.Errorf("lt/socket/debug should default to false")
	}
	if len(s.events) != 15 {
		t.Errorf("expected 15 default events, got %d", len(s.events))
	}
	if s.GetClient() == nil {
		t.Errorf("client should be created")
	}
	if s.smClient != nil {
		t.Errorf("socket mode client should not be created by default")
	}
}

func TestNewSlackFeederFullConfig(t *testing.T) {
	f, err := NewSlackFeeder(map[string]string{
		"slack.bot_token":          "xoxb-bot",
		"slack.app_token":          "xapp-app",
		"slack.verification_token": "verif",
		"slack.addr":               "127.0.0.1:4567",
		"slack.lt_enable":          "true",
		"slack.lt_baseurl":         "https://lt.example",
		"slack.lt_subdomain":       "mysub",
		"slack.socket_mode":        "true",
		"slack.debug":              "true",
		"slack.events":             " custom_event , other_event",
		"ignore_bot":               "false",
	})
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	s := f.(*Slack)
	if s.botToken != "xoxb-bot" || s.appToken != "xapp-app" || s.verificationToken != "verif" {
		t.Errorf("tokens not parsed: %q %q %q", s.botToken, s.appToken, s.verificationToken)
	}
	if s.addr != "127.0.0.1:4567" || s.port != 4567 {
		t.Errorf("wrong addr/port: %s %d", s.addr, s.port)
	}
	if !s.enableLocalTunnel || s.ltBaseURL != "https://lt.example" || s.ltSubdomain != "mysub" {
		t.Errorf("localtunnel config not parsed: %v %q %q", s.enableLocalTunnel, s.ltBaseURL, s.ltSubdomain)
	}
	if !s.socketModeEnabled || s.smClient == nil {
		t.Errorf("socket mode should be enabled with a client")
	}
	if !s.debug {
		t.Errorf("debug should be true")
	}
	if s.ignoreBot {
		t.Errorf("ignoreBot should be false")
	}
	if !s.events["custom_event"] || !s.events["other_event"] {
		t.Errorf("custom events (trimmed) should be enabled: %v", s.events)
	}
}

func TestNewSlackFeederBadPort(t *testing.T) {
	if _, err := NewSlackFeeder(map[string]string{"slack.addr": ":notaport"}); err == nil {
		t.Errorf("expected error for non numeric port")
	}
}

// slkNewFeeder builds a Slack feeder whose propagated messages are collected in the returned slice pointer.
func slkNewFeeder(t *testing.T, conf map[string]string) (*Slack, *[]*data.Message) {
	t.Helper()
	if _, ok := conf["slack.bot_token"]; !ok {
		conf["slack.bot_token"] = "xoxb-test"
	}
	f, err := NewSlackFeeder(conf)
	if err != nil {
		t.Fatalf("constructor error: %s", err)
	}
	s := f.(*Slack)
	bus := EventBus.New()
	s.setBus(bus)
	s.setName("slack")
	s.setRuleName("slackrule")
	s.setID(7)
	s.BotID = "BSELF"
	var mu sync.Mutex
	msgs := []*data.Message{}
	if err := bus.Subscribe(s.GetIdentifier(), func(m *data.Message) {
		mu.Lock()
		msgs = append(msgs, m)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	return s, &msgs
}

func slkCallback(typ string, ev interface{}) slackevents.EventsAPIEvent {
	return slackevents.EventsAPIEvent{
		Type:       slackevents.CallbackEvent,
		InnerEvent: slackevents.EventsAPIInnerEvent{Type: typ, Data: ev},
	}
}

// slkParse parses a raw callback event JSON the same way the HTTP endpoint does.
func slkParse(t *testing.T, inner string) slackevents.EventsAPIEvent {
	t.Helper()
	raw := `{"token":"x","team_id":"T1","type":"event_callback","event":` + inner + `}`
	ev, err := slackevents.ParseEvent(json.RawMessage(raw), slackevents.OptionNoVerifyToken())
	if err != nil {
		t.Fatalf("cannot parse event: %s", err)
	}
	return ev
}

func slkExtra(t *testing.T, m *data.Message, key string) interface{} {
	t.Helper()
	v, ok := m.GetExtra()[key]
	if !ok {
		t.Errorf("extra %q missing in %v", key, m.GetExtra())
	}
	return v
}

func TestSlackEventHandlerAppMention(t *testing.T) {
	s, msgs := slkNewFeeder(t, map[string]string{})
	s.eventHandler(slkCallback("app_mention", &slackevents.AppMentionEvent{
		Type: "app_mention", User: "U1", Text: "hello <@BOT>", Channel: "C1", TimeStamp: "1.2",
	}))
	if len(*msgs) != 1 {
		t.Fatalf("expected 1 message, got %d", len(*msgs))
	}
	m := (*msgs)[0]
	if m.GetMessage() != "hello <@BOT>" {
		t.Errorf("wrong main: %v", m.GetMessage())
	}
	if slkExtra(t, m, "user") != "U1" || slkExtra(t, m, "channel") != "C1" || slkExtra(t, m, "timestamp") != "1.2" {
		t.Errorf("wrong extra: %v", m.GetExtra())
	}
	if slkExtra(t, m, "slackfeeder.botToken") != "xoxb-test" {
		t.Errorf("bot token not propagated")
	}
	if slkExtra(t, m, "source_feeder") != "slack" || slkExtra(t, m, "rule_name") != "slackrule" {
		t.Errorf("base extras not set: %v", m.GetExtra())
	}

	// bot messages are ignored by default
	s.eventHandler(slkCallback("app_mention", &slackevents.AppMentionEvent{Text: "x", BotID: "BOTHER"}))
	// own messages are always ignored
	s.ignoreBot = false
	s.eventHandler(slkCallback("app_mention", &slackevents.AppMentionEvent{Text: "x", BotID: "BSELF"}))
	if len(*msgs) != 1 {
		t.Errorf("bot mentions should be ignored, got %d messages", len(*msgs))
	}
	// other bots are accepted when ignore_bot is false
	s.eventHandler(slkCallback("app_mention", &slackevents.AppMentionEvent{Text: "from bot", BotID: "BOTHER"}))
	if len(*msgs) != 2 || (*msgs)[1].GetMessage() != "from bot" {
		t.Errorf("other bot mention should be propagated when ignore_bot=false")
	}
}

func TestSlackEventHandlerMessageWithFiles(t *testing.T) {
	s, msgs := slkNewFeeder(t, map[string]string{})
	ev := slkParse(t, `{"type":"message","user":"U2","text":"look","channel":"C2","ts":"10.1",
		"files":[{"id":"F1","name":"a.txt","size":12,"is_external":true,"url_private":"https://files/a"},
		         {"id":"F2","name":"b.png","size":34}]}`)
	s.eventHandler(ev)
	if len(*msgs) != 3 {
		t.Fatalf("expected 2 file messages + 1 message, got %d", len(*msgs))
	}
	f1 := (*msgs)[0]
	if f1.GetMessage() != "look" {
		t.Errorf("file message main should be the text: %v", f1.GetMessage())
	}
	if slkExtra(t, f1, "type") != "file_shared" || slkExtra(t, f1, "id") != "F1" || slkExtra(t, f1, "name") != "a.txt" {
		t.Errorf("wrong file extra: %v", f1.GetExtra())
	}
	if slkExtra(t, f1, "size") != "12" || slkExtra(t, f1, "isexternal") != "true" || slkExtra(t, f1, "urlprivate") != "https://files/a" {
		t.Errorf("wrong file int/bool/string conversion: %v", f1.GetExtra())
	}
	if slkExtra(t, f1, "channel") != "C2" || slkExtra(t, f1, "slackfeeder.botToken") != "xoxb-test" {
		t.Errorf("file message should inherit message extras: %v", f1.GetExtra())
	}
	if slkExtra(t, (*msgs)[1], "id") != "F2" {
		t.Errorf("second file wrong: %v", (*msgs)[1].GetExtra())
	}
	last := (*msgs)[2]
	if last.GetMessage() != "look" || slkExtra(t, last, "type") != "message" || slkExtra(t, last, "user") != "U2" {
		t.Errorf("wrong message: %v %v", last.GetMessage(), last.GetExtra())
	}

	// bot messages are dropped
	s.eventHandler(slkParse(t, `{"type":"message","text":"bot","bot_id":"BX"}`))
	if len(*msgs) != 3 {
		t.Errorf("bot message should be ignored")
	}
}

func TestSlackEventHandlerMessageWithoutFileShared(t *testing.T) {
	s, msgs := slkNewFeeder(t, map[string]string{})
	delete(s.events, "file_shared")
	s.eventHandler(slkParse(t, `{"type":"message","user":"U2","text":"t","files":[{"id":"F1"}]}`))
	if len(*msgs) != 1 || (*msgs)[0].GetMessage() != "t" {
		t.Errorf("only the text message expected, got %d", len(*msgs))
	}
}

func TestSlackEventHandlerSimpleEvents(t *testing.T) {
	type tc struct {
		typ    string
		ev     interface{}
		expect map[string]interface{}
	}
	tests := []tc{
		{"member_joined_channel", &slackevents.MemberJoinedChannelEvent{Type: "member_joined_channel", User: "U3", Channel: "C3", Inviter: "U4"},
			map[string]interface{}{"user": "U3", "channel": "C3", "inviter": "U4", "type": "member_joined_channel"}},
		{"member_left_channel", &slackevents.MemberLeftChannelEvent{Type: "member_left_channel", User: "U5", Channel: "C5"},
			map[string]interface{}{"user": "U5", "channel": "C5"}},
		{"app_home_opened", &slackevents.AppHomeOpenedEvent{Type: "app_home_opened", User: "U6", Tab: "home"},
			map[string]interface{}{"user": "U6", "tab": "home"}},
		{"app_uninstalled", &slackevents.AppUninstalledEvent{Type: "app_uninstalled"},
			map[string]interface{}{"type": "app_uninstalled"}},
		{"grid_migration_finished", &slackevents.GridMigrationFinishedEvent{Type: "grid_migration_finished", EnterpriseID: "E1"},
			map[string]interface{}{"type": "grid_migration_finished", "enterprise_id": "E1"}},
		{"grid_migration_started", &slackevents.GridMigrationStartedEvent{Type: "grid_migration_started", EnterpriseID: "E2"},
			map[string]interface{}{"type": "grid_migration_started", "enterprise_id": "E2"}},
		{"reaction_added", &slackevents.ReactionAddedEvent{Type: "reaction_added", User: "U7", Reaction: "thumbsup"},
			map[string]interface{}{"user": "U7", "reaction": "thumbsup"}},
		{"reaction_removed", &slackevents.ReactionRemovedEvent{Type: "reaction_removed", User: "U8", Reaction: "smile"},
			map[string]interface{}{"user": "U8", "reaction": "smile"}},
		{"pin_added", &slackevents.PinAddedEvent{Type: "pin_added", User: "U9", Channel: "C9", HasPins: true},
			map[string]interface{}{"user": "U9", "channel": "C9", "haspins": true}},
		{"pin_removed", &slackevents.PinRemovedEvent{Type: "pin_removed", User: "U10", Channel: "C10"},
			map[string]interface{}{"user": "U10", "channel": "C10", "haspins": false}},
		{"tokens_revoked", &slackevents.TokensRevokedEvent{Type: "tokens_revoked", EventTimestamp: "99"},
			map[string]interface{}{"type": "tokens_revoked", "eventtimestamp": "99"}},
	}
	for _, tt := range tests {
		t.Run(tt.typ, func(t *testing.T) {
			s, msgs := slkNewFeeder(t, map[string]string{})
			s.eventHandler(slkCallback(tt.typ, tt.ev))
			if len(*msgs) != 1 {
				t.Fatalf("expected 1 message, got %d", len(*msgs))
			}
			m := (*msgs)[0]
			if m.GetMessage() != tt.typ {
				t.Errorf("main should be the event type, got %v", m.GetMessage())
			}
			for k, v := range tt.expect {
				if got := slkExtra(t, m, k); got != v {
					t.Errorf("extra %q: expected %v got %v", k, v, got)
				}
			}
			if slkExtra(t, m, "slackfeeder.botToken") != "xoxb-test" {
				t.Errorf("token missing")
			}
		})
	}
}

func TestSlackEventHandlerReactionItem(t *testing.T) {
	s, msgs := slkNewFeeder(t, map[string]string{})
	item := slackevents.Item{Type: "message", Channel: "C1", Timestamp: "5.5"}
	s.eventHandler(slkCallback("reaction_added", &slackevents.ReactionAddedEvent{Reaction: "x", Item: item}))
	if len(*msgs) != 1 {
		t.Fatal("expected 1 message")
	}
	got, ok := (*msgs)[0].GetExtra()["item"].(slackevents.Item)
	if !ok || got.Channel != "C1" || got.Timestamp != "5.5" {
		t.Errorf("non-string fields should be propagated as-is: %#v", (*msgs)[0].GetExtra()["item"])
	}
}

func TestSlackEventHandlerLinkShared(t *testing.T) {
	s, msgs := slkNewFeeder(t, map[string]string{})
	s.eventHandler(slkCallback("link_shared", &slackevents.LinkSharedEvent{
		Type: "link_shared", User: "U1", TimeStamp: "1.1", ThreadTimeStamp: "0.9",
		Links: []slackevents.SharedLinks{
			{Domain: "example.com", URL: "https://example.com/a"},
			{Domain: "foo.org", URL: "https://foo.org/b"},
		},
	}))
	if len(*msgs) != 2 {
		t.Fatalf("expected one message per link, got %d", len(*msgs))
	}
	for i, exp := range []struct{ url, domain string }{{"https://example.com/a", "example.com"}, {"https://foo.org/b", "foo.org"}} {
		m := (*msgs)[i]
		if m.GetMessage() != exp.url {
			t.Errorf("main should be url: %v", m.GetMessage())
		}
		if slkExtra(t, m, "domain") != exp.domain || slkExtra(t, m, "link") != exp.url || slkExtra(t, m, "user") != "U1" ||
			slkExtra(t, m, "timestamp") != "1.1" || slkExtra(t, m, "threadtimestamp") != "0.9" || slkExtra(t, m, "type") != "link_shared" ||
			slkExtra(t, m, "slackfeeder.botToken") != "xoxb-test" {
			t.Errorf("wrong extra: %v", m.GetExtra())
		}
	}
}

func TestSlackEventHandlerIgnored(t *testing.T) {
	s, msgs := slkNewFeeder(t, map[string]string{})
	// not a callback event
	s.eventHandler(slackevents.EventsAPIEvent{Type: slackevents.URLVerification})
	// unknown event type
	s.eventHandler(slkCallback("channel_created", &slackevents.ChannelCreatedEvent{}))
	// file_shared inner events are handled only through message events
	s.eventHandler(slkCallback("file_shared", &slackevents.FileSharedEvent{}))
	if len(*msgs) != 0 {
		t.Errorf("no message expected, got %d", len(*msgs))
	}
	// a configured custom event with unhandled data type is propagated with type as text
	s.events["custom"] = true
	s.eventHandler(slkCallback("custom", nil))
	if len(*msgs) != 1 || (*msgs)[0].GetMessage() != "custom" {
		t.Errorf("custom event should be propagated with type as main")
	}
}

func TestSlackPropagateFilesDoesNotMutateExtra(t *testing.T) {
	s, msgs := slkNewFeeder(t, map[string]string{})
	extra := map[string]interface{}{"type": "message", "k": "v"}
	s.propagateFiles("txt", extra, []slack.File{{ID: "F9", Lines: 3}})
	if extra["type"] != "message" || len(extra) != 2 {
		t.Errorf("input extra must not be modified: %v", extra)
	}
	if len(*msgs) != 1 {
		t.Fatal("expected 1 message")
	}
	m := (*msgs)[0]
	if slkExtra(t, m, "k") != "v" || slkExtra(t, m, "id") != "F9" || slkExtra(t, m, "lines") != "3" || slkExtra(t, m, "type") != "file_shared" {
		t.Errorf("wrong extra: %v", m.GetExtra())
	}
	s.propagateFiles("txt", extra, nil)
	if len(*msgs) != 1 {
		t.Errorf("no files, no messages")
	}
}

func TestSlackGetBotInfo(t *testing.T) {
	var gotToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth.test" {
			http.NotFound(w, r)
			return
		}
		_ = r.ParseForm()
		gotToken = r.Header.Get("Authorization") + r.Form.Get("token")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"team":"MyTeam","user":"mybot","team_id":"T1","user_id":"U1","bot_id":"B1"}`))
	}))
	defer srv.Close()

	s, _ := slkNewFeeder(t, map[string]string{"slack.bot_token": "xoxb-secret"})
	s.client = slack.New(s.botToken, slack.OptionAPIURL(srv.URL+"/"))
	s.getBotInfo()
	if s.Team != "MyTeam" || s.User != "mybot" || s.TeamID != "T1" || s.UserID != "U1" || s.BotID != "B1" {
		t.Errorf("bot info not stored: %+v", s)
	}
	if gotToken == "" || !(gotToken == "Bearer xoxb-secret" || gotToken == "xoxb-secret") {
		t.Errorf("token not sent to auth.test: %q", gotToken)
	}
}

func TestSlackStopAndOnEvent(t *testing.T) {
	// http mode with a server that was never started
	s, _ := slkNewFeeder(t, map[string]string{})
	s.server = &http.Server{Addr: "127.0.0.1:0"}
	s.isRunning.Store(true)
	s.OnEvent(&data.Event{})
	s.Stop()
	if s.IsRunning() {
		t.Errorf("feeder should not be running after Stop")
	}

	// http mode without server
	s2, _ := slkNewFeeder(t, map[string]string{})
	s2.Stop()

	// socket mode: Stop releases the wait group taken by startEventsEndpoint
	s3, _ := slkNewFeeder(t, map[string]string{"slack.socket_mode": "true"})
	s3.wg.Add(1)
	s3.isRunning.Store(true)
	s3.Stop()
	if s3.IsRunning() {
		t.Errorf("socket mode feeder should not be running after Stop")
	}
}
