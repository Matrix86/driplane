package feeders

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Matrix86/driplane/data"
	"github.com/asaskevich/EventBus"
	twitter "github.com/g8rswimmer/go-twitter/v2"
)

func twtNewFeeder(t *testing.T, conf map[string]string) (*Twitter, chan *data.Message) {
	t.Helper()
	feeder, err := NewTwitterFeeder(conf)
	if err != nil {
		t.Fatalf("NewTwitterFeeder: %s", err)
	}
	f := feeder.(*Twitter)
	bus := EventBus.New()
	f.setBus(bus)
	f.setName("twitterfeeder")
	f.setRuleName("twitterrule")
	f.setID(1)
	received := make(chan *data.Message, 100)
	bus.Subscribe(f.GetIdentifier(), func(msg *data.Message) {
		received <- msg
	})
	return f, received
}

func twtDrain(ch chan *data.Message) []*data.Message {
	var out []*data.Message
	for {
		select {
		case m := <-ch:
			out = append(out, m)
		default:
			return out
		}
	}
}

func twtCheckExtra(t *testing.T, msg *data.Message, want map[string]string) {
	t.Helper()
	for k, v := range want {
		if got := msg.GetExtra()[k]; got != v {
			t.Errorf("extra %s: got %v want %q", k, got, v)
		}
	}
}

func TestNewTwitterFeederDefaults(t *testing.T) {
	f, _ := twtNewFeeder(t, map[string]string{})
	if !f.retweet || !f.quoted || f.stallWarnings || f.retry != 10 ||
		len(f.languages) != 0 || len(f.twitterRules) != 0 || f.keywords != "" || f.users != "" || f.bearerToken != "" {
		t.Errorf("unexpected defaults: %+v", f)
	}
}

func TestNewTwitterFeederConfig(t *testing.T) {
	f, _ := twtNewFeeder(t, map[string]string{
		"twitter.bearerToken":     "TOKEN",
		"twitter.keywords":        "golang, rust",
		"twitter.users":           "alice,bob",
		"twitter.rules":           "tag1:from:alice has:links|tag2:cats|invalidrule",
		"twitter.languages":       "en, it",
		"twitter.disable_retweet": "true",
		"twitter.disable_quoted":  "true",
	})
	if f.bearerToken != "TOKEN" || f.keywords != "golang, rust" || f.users != "alice,bob" {
		t.Errorf("unexpected values: %+v", f)
	}
	if f.retweet || f.quoted {
		t.Errorf("retweet and quoted should be disabled")
	}
	wantRules := map[string]string{"tag1": "from:alice has:links", "tag2": "cats"}
	if len(f.twitterRules) != len(wantRules) {
		t.Errorf("rules: got %v want %v", f.twitterRules, wantRules)
	}
	for k, v := range wantRules {
		if f.twitterRules[k] != v {
			t.Errorf("rule %s: got %q want %q", k, f.twitterRules[k], v)
		}
	}
	if len(f.languages) != 2 || !f.languages["en"] || !f.languages["it"] {
		t.Errorf("languages: %v", f.languages)
	}

	// any value different from "true" keeps them enabled
	f, _ = twtNewFeeder(t, map[string]string{"twitter.disable_retweet": "yes", "twitter.disable_quoted": "1"})
	if !f.retweet || !f.quoted {
		t.Errorf("retweet and quoted should be enabled")
	}
}

func TestNewTwitterFeederRuleTooLong(t *testing.T) {
	_, err := NewTwitterFeeder(map[string]string{"twitter.rules": "tag:" + strings.Repeat("a", 513)})
	if err == nil || !strings.Contains(err.Error(), "512") {
		t.Fatalf("expected length error, got %v", err)
	}
	// exactly 512 is allowed
	if _, err := NewTwitterFeeder(map[string]string{"twitter.rules": "tag:" + strings.Repeat("a", 512)}); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
}

func TestTwitterAuthorizeAdd(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://localhost/", nil)
	authorize{Token: "secret"}.Add(req)
	if got := req.Header.Get("Authorization"); got != "Bearer secret" {
		t.Errorf("got %q", got)
	}
}

func twtIncludes() *twitter.TweetRawIncludes {
	return &twitter.TweetRawIncludes{
		Users: []*twitter.UserObj{
			{ID: "u1", Name: "Alice", UserName: "alice"},
			{ID: "u2", Name: "Bob", UserName: "bob"},
		},
		Tweets: []*twitter.TweetObj{
			{ID: "t-orig", Text: "the original text", AuthorID: "u2"},
			{ID: "t-orphan", Text: "orphan", AuthorID: "missing"},
		},
	}
}

func TestTwitterHandleTweetPlain(t *testing.T) {
	f, received := twtNewFeeder(t, map[string]string{})
	f.handleTweet(&twitter.TweetMessage{Raw: &twitter.TweetRaw{
		Tweets: []*twitter.TweetObj{
			{ID: "100", Text: "hello world", AuthorID: "u1", Language: "en", Source: "web", InReplyToUserID: "u2"},
		},
		Includes:      twtIncludes(),
		MatchingRules: []*twitter.MatchingRule{{Id: "1", Tag: "keywords_rule"}, {Id: "2", Tag: "users_rule"}},
	}})

	msgs := twtDrain(received)
	if len(msgs) != 1 {
		t.Fatalf("expected 1 message, got %d", len(msgs))
	}
	if msgs[0].GetMessage() != "hello world" {
		t.Errorf("text: %v", msgs[0].GetMessage())
	}
	twtCheckExtra(t, msgs[0], map[string]string{
		"link":           "https://twitter.com/alice/statuses/100",
		"language":       "en",
		"username":       "alice",
		"name":           "Alice",
		"author_id":      "u1",
		"source_client":  "web",
		"quoted":         "false",
		"retweet":        "false",
		"response":       "false",
		"matched_rules":  "keywords_rule,users_rule",
		"reply_for_user": "u2",
		"source_feeder":  "twitterfeeder",
		"rule_name":      "twitterrule",
	})
	if _, ok := msgs[0].GetExtra()["original_link"]; ok {
		t.Error("original_link must not be set for a plain tweet")
	}
}

func TestTwitterHandleTweetReferenced(t *testing.T) {
	tests := []struct {
		name     string
		refType  string
		wantText string
		want     map[string]string
	}{
		{"quoted", "quoted", "my comment", map[string]string{"quoted": "true", "retweet": "false", "response": "false"}},
		{"reply", "replied_to", "my comment", map[string]string{"quoted": "false", "retweet": "false", "response": "true"}},
		{"retweet", "retweeted", "the original text", map[string]string{"quoted": "false", "retweet": "true", "response": "false"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, received := twtNewFeeder(t, map[string]string{})
			f.handleTweet(&twitter.TweetMessage{Raw: &twitter.TweetRaw{
				Tweets: []*twitter.TweetObj{{
					ID: "200", Text: "my comment", AuthorID: "u1",
					ReferencedTweets: []*twitter.TweetReferencedTweetObj{
						{Type: tt.refType, ID: "t-missing"}, // not in the includes: skipped
						{Type: tt.refType, ID: "t-orphan"},  // author not in the includes: skipped
						{Type: tt.refType, ID: "t-orig"},
					},
				}},
				Includes: twtIncludes(),
			}})
			msgs := twtDrain(received)
			if len(msgs) != 1 {
				t.Fatalf("expected 1 message, got %d", len(msgs))
			}
			if msgs[0].GetMessage() != tt.wantText {
				t.Errorf("text: got %v want %q", msgs[0].GetMessage(), tt.wantText)
			}
			want := map[string]string{
				"original_link":     "https://twitter.com/bob/statuses/t-orig",
				"original_username": "bob",
				"original_name":     "Bob",
				"original_text":     "the original text",
				"original_userid":   "u2",
				"link":              "https://twitter.com/alice/statuses/200",
				"matched_rules":     "",
			}
			for k, v := range tt.want {
				want[k] = v
			}
			twtCheckExtra(t, msgs[0], want)
		})
	}
}

func TestTwitterHandleTweetFilters(t *testing.T) {
	raw := func() *twitter.TweetMessage {
		return &twitter.TweetMessage{Raw: &twitter.TweetRaw{
			Tweets: []*twitter.TweetObj{
				{ID: "1", Text: "english", AuthorID: "u1", Language: "en"},
				{ID: "2", Text: "italiano", AuthorID: "u1", Language: "it"},
				{ID: "3", Text: "unknown author", AuthorID: "nobody", Language: "en"},
				{ID: "4", Text: "RT", AuthorID: "u1", Language: "en",
					ReferencedTweets: []*twitter.TweetReferencedTweetObj{{Type: "retweeted", ID: "t-orig"}}},
				{ID: "5", Text: "quote", AuthorID: "u1", Language: "en",
					ReferencedTweets: []*twitter.TweetReferencedTweetObj{{Type: "quoted", ID: "t-orig"}}},
			},
			Includes: twtIncludes(),
		}}
	}
	texts := func(msgs []*data.Message) []string {
		var s []string
		for _, m := range msgs {
			s = append(s, m.GetMessage().(string))
		}
		return s
	}

	// no filter: the unknown author is the only one dropped
	f, received := twtNewFeeder(t, map[string]string{})
	f.handleTweet(raw())
	if got := strings.Join(texts(twtDrain(received)), "|"); got != "english|italiano|the original text|quote" {
		t.Errorf("no filters: got %q", got)
	}

	// language filter
	f, received = twtNewFeeder(t, map[string]string{"twitter.languages": "it"})
	f.handleTweet(raw())
	if got := strings.Join(texts(twtDrain(received)), "|"); got != "italiano" {
		t.Errorf("language filter: got %q", got)
	}

	// retweets and quotes disabled
	f, received = twtNewFeeder(t, map[string]string{"twitter.disable_retweet": "true", "twitter.disable_quoted": "true"})
	f.handleTweet(raw())
	if got := strings.Join(texts(twtDrain(received)), "|"); got != "english|italiano" {
		t.Errorf("retweet/quote filter: got %q", got)
	}
}

// twtAPI is a fake Twitter API v2 serving the filtered stream endpoints
type twtAPI struct {
	mu         sync.Mutex
	auth       []string
	added      []twitter.TweetSearchStreamRule
	deleted    []string
	streamHits int
	addStatus  int

	streamLines []string
	done        chan struct{}
	srv         *httptest.Server
}

func twtStartAPI(t *testing.T, addStatus int, lines ...string) *twtAPI {
	t.Helper()
	api := &twtAPI{addStatus: addStatus, streamLines: lines, done: make(chan struct{})}
	mux := http.NewServeMux()
	mux.HandleFunc("/2/tweets/search/stream/rules", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Add    []twitter.TweetSearchStreamRule `json:"add"`
			Delete struct {
				IDs []string `json:"ids"`
			} `json:"delete"`
		}
		_ = json.Unmarshal(body, &req)

		api.mu.Lock()
		defer api.mu.Unlock()
		api.auth = append(api.auth, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")

		if len(req.Delete.IDs) > 0 {
			api.deleted = append(api.deleted, req.Delete.IDs...)
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"meta":{"sent":"2023-01-01T00:00:00Z","summary":{"deleted":1}}}`)
			return
		}

		api.added = append(api.added, req.Add...)
		if api.addStatus != http.StatusCreated {
			w.WriteHeader(api.addStatus)
			_, _ = io.WriteString(w, `not json`)
			return
		}
		type entity struct {
			ID    string `json:"id"`
			Value string `json:"value"`
			Tag   string `json:"tag"`
		}
		resp := struct {
			Data   []entity                 `json:"data"`
			Errors []map[string]interface{} `json:"errors"`
		}{}
		for i, rule := range req.Add {
			resp.Data = append(resp.Data, entity{ID: "id-" + rule.Tag, Value: rule.Value, Tag: rule.Tag})
			if i == 0 {
				resp.Errors = append(resp.Errors, map[string]interface{}{"value": rule.Value, "title": "DuplicateRule"})
			}
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(resp)
	})
	mux.HandleFunc("/2/tweets/search/stream", func(w http.ResponseWriter, r *http.Request) {
		api.mu.Lock()
		api.auth = append(api.auth, r.Header.Get("Authorization"))
		api.streamHits++
		api.mu.Unlock()

		w.WriteHeader(http.StatusOK)
		for _, l := range api.streamLines {
			_, _ = io.WriteString(w, l+"\r\n")
			w.(http.Flusher).Flush()
		}
		select {
		case <-api.done:
		case <-r.Context().Done():
		}
	})
	api.srv = httptest.NewServer(mux)
	t.Cleanup(api.srv.Close)
	return api
}

type twtRewriteTransport struct {
	target *url.URL
	next   http.RoundTripper
}

func (rt twtRewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.URL.Scheme = rt.target.Scheme
	r.URL.Host = rt.target.Host
	r.Host = rt.target.Host
	return rt.next.RoundTrip(r)
}

// twtRedirectDefaultClient points http.DefaultClient (hardcoded in Start) to
// the fake API. The returned function restores it.
func twtRedirectDefaultClient(t *testing.T, api *twtAPI) func() {
	t.Helper()
	u, _ := url.Parse(api.srv.URL)
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = twtRewriteTransport{target: u, next: api.srv.Client().Transport}
	return func() { http.DefaultClient.Transport = old }
}

const twtStreamTweet = `{"data":{"id":"500","text":"streamed tweet","author_id":"u1","lang":"en"},` +
	`"includes":{"users":[{"id":"u1","name":"Alice","username":"alice"}]},` +
	`"matching_rules":[{"id":"id-keywords_rule","tag":"keywords_rule"}]}`

func TestTwitterStartStop(t *testing.T) {
	api := twtStartAPI(t, http.StatusCreated,
		`{"info":{"message":"hello","sent":"2023-01-01T00:00:00Z"}}`,
		`{"errors":[{"title":"ConnectionException","connection_issue":"TooManyConnections","detail":"d","type":"t"}]}`,
		`{"errors":[{"title":"operational-disconnect","disconnect_type":"UpstreamOperationalDisconnect","detail":"d","type":"t"}]}`,
		twtStreamTweet,
	)
	restore := twtRedirectDefaultClient(t, api)
	defer restore()
	defer close(api.done)

	f, received := twtNewFeeder(t, map[string]string{
		"twitter.bearerToken": "TOKEN",
		"twitter.keywords":    "golang, rust ",
		"twitter.users":       "alice, bob",
		"twitter.rules":       "custom:cats",
	})
	f.Start()
	if !f.IsRunning() {
		t.Fatal("feeder should be running")
	}

	select {
	case m := <-received:
		if m.GetMessage() != "streamed tweet" {
			t.Errorf("unexpected message %v", m.GetMessage())
		}
		twtCheckExtra(t, m, map[string]string{
			"link":          "https://twitter.com/alice/statuses/500",
			"username":      "alice",
			"matched_rules": "keywords_rule",
		})
	case <-time.After(5 * time.Second):
		t.Fatal("no tweet received")
	}

	ids := make([]string, len(f.ruleIDs))
	for i, id := range f.ruleIDs {
		ids[i] = string(id)
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != "id-custom,id-keywords_rule,id-users_rule" {
		t.Errorf("rule IDs: %v", ids)
	}

	f.OnEvent(&data.Event{Type: "other"})
	if !f.IsRunning() {
		t.Fatal("a non shutdown event must not stop the feeder")
	}
	f.OnEvent(&data.Event{Type: "shutdown"})
	if f.IsRunning() {
		t.Error("feeder should be stopped")
	}
	if len(f.ruleIDs) != 0 {
		t.Errorf("rules should be cleaned, got %v", f.ruleIDs)
	}
	// a second shutdown is ignored (Stop would panic closing closeChan twice)
	f.OnEvent(&data.Event{Type: "shutdown"})

	api.mu.Lock()
	defer api.mu.Unlock()
	rules := map[string]string{}
	for _, r := range api.added {
		rules[r.Tag] = r.Value
	}
	wantRules := map[string]string{
		"keywords_rule": "golang OR rust",
		"users_rule":    "@alice OR @bob",
		"custom":        "cats",
	}
	if len(rules) != len(wantRules) {
		t.Errorf("added rules: got %v want %v", rules, wantRules)
	}
	for k, v := range wantRules {
		if rules[k] != v {
			t.Errorf("rule %s: got %q want %q", k, rules[k], v)
		}
	}
	sort.Strings(api.deleted)
	if strings.Join(api.deleted, ",") != "id-custom,id-keywords_rule,id-users_rule" {
		t.Errorf("deleted rules: %v", api.deleted)
	}
	if api.streamHits != 1 {
		t.Errorf("stream hits: %d", api.streamHits)
	}
	for _, a := range api.auth {
		if a != "Bearer TOKEN" {
			t.Errorf("wrong Authorization header %q", a)
		}
	}
}

func TestTwitterStartWithoutRules(t *testing.T) {
	api := twtStartAPI(t, http.StatusCreated, twtStreamTweet)
	restore := twtRedirectDefaultClient(t, api)
	defer restore()
	defer close(api.done)

	f, received := twtNewFeeder(t, map[string]string{"twitter.bearerToken": "TOKEN"})
	f.Start()
	select {
	case m := <-received:
		if m.GetMessage() != "streamed tweet" {
			t.Errorf("unexpected message %v", m.GetMessage())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no tweet received")
	}
	f.Stop()

	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.added) != 0 || len(api.deleted) != 0 {
		t.Errorf("no rule should be added or deleted: added=%v deleted=%v", api.added, api.deleted)
	}
}

func TestTwitterStartAddRuleFailure(t *testing.T) {
	api := twtStartAPI(t, http.StatusBadRequest, twtStreamTweet)
	restore := twtRedirectDefaultClient(t, api)
	defer restore()
	defer close(api.done)

	f, received := twtNewFeeder(t, map[string]string{"twitter.bearerToken": "TOKEN", "twitter.keywords": "go"})
	f.Start()
	select {
	case <-received:
	case <-time.After(5 * time.Second):
		t.Fatal("no tweet received")
	}
	if len(f.ruleIDs) != 0 {
		t.Errorf("no rule ID expected, got %v", f.ruleIDs)
	}
	f.Stop()

	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.added) != 1 || len(api.deleted) != 0 {
		t.Errorf("unexpected rules: added=%v deleted=%v", api.added, api.deleted)
	}
}

func TestTwitterCleanRulesError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	f, _ := twtNewFeeder(t, map[string]string{})
	f.client = &twitter.Client{Authorizer: authorize{Token: "x"}, Client: srv.Client(), Host: srv.URL}
	f.ruleIDs = []twitter.TweetSearchStreamRuleID{"a", "b"}
	f.cleanRules()
	if len(f.ruleIDs) != 0 {
		t.Errorf("ruleIDs must be reset even on error, got %v", f.ruleIDs)
	}
}
