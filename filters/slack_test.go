package filters

import (
	"encoding/json"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/Matrix86/driplane/data"
	"github.com/slack-go/slack"
)

func TestNewSlackFilter(t *testing.T) {
	type Test struct {
		Name           string
		Conf           map[string]string
		ExpectedFilter *Slack
		ExpectedError  string
	}
	tpl, _ := template.New("test").Parse("test")
	tests := []Test{
		{"ActionSendMessage", map[string]string{"action": "send_message", "target": "main", "botToken": "botToken", "text": "test", "to": "test", "filename": "test", "url": "test"}, &Slack{action: "send_message", target: "main", botToken: "botToken", to: tpl, filename: tpl, body: tpl, downloadURL: tpl}, ""},
		{"ToNotSpecified", map[string]string{"action": "send_message"}, nil, "destination 'to' is mandatory with this action"},
	}

	for _, v := range tests {
		filter, err := NewSlackFilter(v.Conf)
		if v.ExpectedError == "" {
			if err != nil {
				t.Errorf("%s: wrong error: expected=nil had=%#v", v.Name, err)
			}
		} else {
			if err != nil {
				if err.Error() != v.ExpectedError {
					t.Errorf("%s: wrong error: expected=%#v had=%#v", v.Name, v.ExpectedError, err.Error())
				}
			} else {
				t.Errorf("%s: wrong error: expected=%#v had=%#v", v.Name, v.ExpectedError, nil)
			}
		}
		if v.ExpectedFilter != nil {
			if filter != nil {
				if e, ok := filter.(*Slack); ok {
					if v.ExpectedFilter.target != e.target {
						t.Errorf("%s: wrong target: expected=%#v had=%#v", v.Name, v.ExpectedFilter.target, e.target)
					}
					if v.ExpectedFilter.action != e.action {
						t.Errorf("%s: wrong action: expected=%#v had=%#v", v.Name, v.ExpectedFilter.action, e.action)
					}
					if v.ExpectedFilter.botToken != e.botToken {
						t.Errorf("%s: wrong botToken: expected=%#v had=%#v", v.Name, v.ExpectedFilter.botToken, e.botToken)
					}
					if v.ExpectedFilter.filename != nil && reflect.DeepEqual(v.ExpectedFilter.filename, e.filename) {
						t.Errorf("%s: wrong filename: expected=%#v had=%#v", v.Name, v.ExpectedFilter.filename, e.filename)
					}
					if v.ExpectedFilter.downloadURL != nil && reflect.DeepEqual(v.ExpectedFilter.downloadURL, e.downloadURL) {
						t.Errorf("%s: wrong downloadURL: expected=%#v had=%#v", v.Name, v.ExpectedFilter.downloadURL, e.downloadURL)
					}
					if v.ExpectedFilter.body != nil && reflect.DeepEqual(v.ExpectedFilter.body, e.body) {
						t.Errorf("%s: wrong body: expected=%#v had=%#v", v.Name, v.ExpectedFilter.body, e.body)
					}
					if v.ExpectedFilter.to != nil && reflect.DeepEqual(v.ExpectedFilter.to, e.to) {
						t.Errorf("%s: wrong to: expected=%#v had=%#v", v.Name, v.ExpectedFilter.to, e.to)
					}
				}
			} else {
				t.Errorf("%s: wrong filter: expected=%#v had=%#v", v.Name, v.ExpectedFilter, nil)
			}
		} else {
			if filter != nil {
				t.Errorf("%s: wrong pointer: expected=%#v had=%#v", v.Name, v.ExpectedFilter, filter)
			}
		}
	}
}

func TestNewSlackFilterSprigFunctions(t *testing.T) {
	filter, err := NewSlackFilter(map[string]string{
		"action":   "send_message",
		"text":     "{{ .main | upper }}",
		"to":       "{{ .main | lower }}",
		"botToken": "token",
	})
	if err != nil {
		t.Fatalf("constructor should accept sprig functions: %s", err)
	}
	f := filter.(*Slack)
	if f.body == nil {
		t.Error("body template should be set")
	}
	if f.to == nil {
		t.Error("to template should be set")
	}
}

func TestSlack_DoFilter(t *testing.T) {
	type Test struct {
		Name          string
		Conf          map[string]string
		Message       *data.Message
		ExpectedBool  bool
		ExpectedError string
	}
	tests := []Test{
		{"NotTokenFound", map[string]string{"action": "send_message", "to": "test"}, data.NewMessage(""), false, "slack bot botToken not found"},
		{"SendMessageWithText", map[string]string{"action": "send_message", "to": "test", "text": "test", "botToken": "botToken"}, data.NewMessage(""), false, "sendMessage: slack returned: invalid_auth"},
		{"SendMessageFromMain", map[string]string{"action": "send_message", "to": "test", "target": "main", "botToken": "botToken"}, data.NewMessage(""), false, "sendMessage: slack returned: invalid_auth"},
	}

	for _, v := range tests {
		filter, _ := NewSlackFilter(v.Conf)

		b, err := filter.DoFilter(v.Message)
		if v.ExpectedError == "" {
			if err != nil {
				t.Errorf("%s: wrong error: expected=nil had=%#v", v.Name, err)
			}
		} else {
			if err != nil {
				if err.Error() != v.ExpectedError {
					t.Errorf("%s: wrong error: expected=%#v had=%#v", v.Name, v.ExpectedError, err.Error())
				}
			} else {
				t.Errorf("%s: wrong error: expected=%#v had=%#v", v.Name, v.ExpectedError, nil)
			}
			if b != v.ExpectedBool {
				t.Errorf("%s: wrong bool: expected=%#v had=%#v", v.Name, v.ExpectedBool, b)
			}
		}
	}
}

// slkRequest is a request recorded by the fake Slack API.
type slkRequest struct {
	Path   string
	Auth   string
	Form   map[string]string
	Body   string
	Method string
}

// slkFakeAPI is an httptest server emulating the Slack Web API endpoints used by the filter.
type slkFakeAPI struct {
	srv      *httptest.Server
	mu       sync.Mutex
	reqs     []slkRequest
	fail     map[string]string // path -> slack error
	status   map[string]int    // path -> http status
	download string
}

func slkNewFakeAPI(t *testing.T) *slkFakeAPI {
	t.Helper()
	f := &slkFakeAPI{fail: map[string]string{}, status: map[string]int{}, download: "file-content"}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *slkFakeAPI) handle(w http.ResponseWriter, r *http.Request) {
	rec := slkRequest{Path: r.URL.Path, Auth: r.Header.Get("Authorization"), Form: map[string]string{}, Method: r.Method}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		if err := r.ParseMultipartForm(1 << 20); err == nil {
			for k, v := range r.MultipartForm.Value {
				rec.Form[k] = v[0]
			}
			for k, fhs := range r.MultipartForm.File {
				fh, _ := fhs[0].Open()
				b, _ := io.ReadAll(fh)
				rec.Form["file:"+k] = fhs[0].Filename + "=" + string(b)
			}
		}
	} else {
		_ = r.ParseForm()
		for k, v := range r.Form {
			rec.Form[k] = v[0]
		}
	}
	f.mu.Lock()
	f.reqs = append(f.reqs, rec)
	errMsg := f.fail[r.URL.Path]
	st := f.status[r.URL.Path]
	f.mu.Unlock()

	if st != 0 {
		w.WriteHeader(st)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if errMsg != "" {
		_, _ = w.Write([]byte(`{"ok":false,"error":"` + errMsg + `"}`))
		return
	}
	switch r.URL.Path {
	case "/chat.postMessage":
		_, _ = w.Write([]byte(`{"ok":true,"channel":"` + rec.Form["channel"] + `","ts":"1.1"}`))
	case "/files.getUploadURLExternal":
		_, _ = w.Write([]byte(`{"ok":true,"upload_url":"` + f.srv.URL + `/upload","file_id":"F123"}`))
	case "/upload":
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("OK"))
	case "/files.completeUploadExternal":
		_, _ = w.Write([]byte(`{"ok":true,"files":[{"id":"F123","title":"t"}]}`))
	case "/users.info":
		_, _ = w.Write([]byte(`{"ok":true,"user":{"id":"` + rec.Form["user"] + `","name":"alice","real_name":"Alice A","is_admin":true,"profile":{"email":"alice@example.com"}}}`))
	case "/download":
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte(f.download))
	default:
		_, _ = w.Write([]byte(`{"ok":false,"error":"unknown_method"}`))
	}
}

func (f *slkFakeAPI) client(token string) *slack.Client {
	return slack.New(token, slack.OptionAPIURL(f.srv.URL+"/"))
}

func (f *slkFakeAPI) requests(path string) []slkRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []slkRequest{}
	for _, r := range f.reqs {
		if r.Path == path {
			out = append(out, r)
		}
	}
	return out
}

// slkRedirectTransport sends requests addressed to slack.com to the fake API server,
// everything else goes through the wrapped transport.
type slkRedirectTransport struct {
	target *url.URL
	next   http.RoundTripper
}

func (r *slkRedirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == "slack.com" {
		req = req.Clone(req.Context())
		req.URL.Scheme = r.target.Scheme
		req.URL.Host = r.target.Host
		req.URL.Path = strings.TrimPrefix(req.URL.Path, "/api")
		req.Host = r.target.Host
	}
	return r.next.RoundTrip(req)
}

// slkUseFakeAPI redirects the slack.com API to the fake server. DoFilter builds its own
// client with the default (const) API URL and a plain http.Client, so swapping
// http.DefaultTransport is the only injection point available without touching non-test code.
func slkUseFakeAPI(t *testing.T, f *slkFakeAPI) {
	t.Helper()
	u, _ := url.Parse(f.srv.URL)
	old := http.DefaultTransport
	http.DefaultTransport = &slkRedirectTransport{target: u, next: old}
	t.Cleanup(func() { http.DefaultTransport = old })
}

func slkNewFilter(t *testing.T, conf map[string]string) *Slack {
	t.Helper()
	f, err := NewSlackFilter(conf)
	if err != nil {
		t.Fatalf("constructor error: %s", err)
	}
	return f.(*Slack)
}

func TestNewSlackFilterMoreParams(t *testing.T) {
	f := slkNewFilter(t, map[string]string{"action": "download_file", "blocks": "true"})
	if !f.blocks || f.action != "download_file" || f.to != nil {
		t.Errorf("wrong parsing: %+v", f)
	}
	if slkNewFilter(t, map[string]string{"action": "user_info", "blocks": "false"}).blocks {
		t.Errorf("blocks should be false")
	}
	if _, err := NewSlackFilter(map[string]string{"action": "send_file"}); err == nil {
		t.Errorf("send_file without 'to' should fail")
	}
	for _, k := range []string{"text", "filename", "url", "to"} {
		if _, err := NewSlackFilter(map[string]string{"action": "user_info", k: "{{ .main "}); err == nil {
			t.Errorf("invalid template in %q should fail", k)
		}
	}
	if _, ok := filterFactories["slackfilter"]; !ok {
		t.Errorf("slack filter should be registered")
	}
	f.OnEvent(&data.Event{})
}

func TestSlackSendMessageText(t *testing.T) {
	api := slkNewFakeAPI(t)
	f := slkNewFilter(t, map[string]string{"to": "C1"})
	if err := f.sendMessageText(api.client("xoxb-1"), "C42", "hello world"); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	reqs := api.requests("/chat.postMessage")
	if len(reqs) != 1 {
		t.Fatalf("expected 1 postMessage, got %d", len(reqs))
	}
	if reqs[0].Form["channel"] != "C42" || reqs[0].Form["text"] != "hello world" {
		t.Errorf("wrong params: %v", reqs[0].Form)
	}
	if reqs[0].Auth != "Bearer xoxb-1" && reqs[0].Form["token"] != "xoxb-1" {
		t.Errorf("token not sent: %+v", reqs[0])
	}

	api.fail["/chat.postMessage"] = "channel_not_found"
	err := f.sendMessageText(api.client("xoxb-1"), "C42", "x")
	if err == nil || err.Error() != "sendMessage: slack returned: channel_not_found" {
		t.Errorf("wrong error: %v", err)
	}
}

func TestSlackSendMessageBlocks(t *testing.T) {
	api := slkNewFakeAPI(t)
	f := slkNewFilter(t, map[string]string{"to": "C1"})
	c := api.client("xoxb-1")
	jb := `{"blocks":[{"type":"section","text":{"type":"mrkdwn","text":"*hi*"}},{"type":"divider"}]}`
	if err := f.sendMessageBlocks(c, "C7", jb); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	reqs := api.requests("/chat.postMessage")
	if len(reqs) != 1 || reqs[0].Form["channel"] != "C7" {
		t.Fatalf("wrong requests: %+v", reqs)
	}
	var blocks []map[string]interface{}
	if err := json.Unmarshal([]byte(reqs[0].Form["blocks"]), &blocks); err != nil {
		t.Fatalf("blocks param not json: %q", reqs[0].Form["blocks"])
	}
	if len(blocks) != 2 || blocks[0]["type"] != "section" || blocks[1]["type"] != "divider" {
		t.Errorf("wrong blocks sent: %v", blocks)
	}

	if err := f.sendMessageBlocks(c, "C7", "not json"); err == nil || !strings.HasPrefix(err.Error(), "sendMessageBlocks: unmarshalling") {
		t.Errorf("wrong error for invalid json: %v", err)
	}
	// a top level array is not a map: jsonArray stays empty
	if err := f.sendMessageBlocks(c, "C7", `[1,2]`); err == nil || !strings.HasPrefix(err.Error(), "sendMessageBlocks: blocks unmarshalling") {
		t.Errorf("wrong error for array: %v", err)
	}
	if err := f.sendMessageBlocks(c, "C7", `{"blocks":[{"type":"unknown_block_type"}]}`); err != nil {
		// unknown blocks are accepted by slack-go as UnknownBlock; just ensure no panic
		t.Logf("unknown block error: %s", err)
	}
	api.fail["/chat.postMessage"] = "invalid_blocks"
	if err := f.sendMessageBlocks(c, "C7", jb); err == nil || err.Error() != "sendMessage: slack returned: invalid_blocks" {
		t.Errorf("wrong error: %v", err)
	}
}

func TestSlackSendFile(t *testing.T) {
	api := slkNewFakeAPI(t)
	f := slkNewFilter(t, map[string]string{"to": "C1"})
	c := api.client("xoxb-1")
	fn := filepath.Join(t.TempDir(), "report.txt")
	if err := os.WriteFile(fn, []byte("abcdef"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := f.sendFile(c, "C9", fn); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	g := api.requests("/files.getUploadURLExternal")
	if len(g) != 1 || g[0].Form["filename"] != "report.txt" || g[0].Form["length"] != "6" {
		t.Errorf("wrong getUploadURLExternal: %+v", g)
	}
	u := api.requests("/upload")
	if len(u) != 1 || u[0].Form["file:file"] != "report.txt=abcdef" {
		t.Errorf("wrong upload: %+v", u)
	}
	cu := api.requests("/files.completeUploadExternal")
	if len(cu) != 1 || cu[0].Form["channel_id"] != "C9" || !strings.Contains(cu[0].Form["files"], "F123") {
		t.Errorf("wrong completeUploadExternal: %+v", cu)
	}

	if err := f.sendFile(c, "C9", filepath.Join(t.TempDir(), "missing")); err == nil || !strings.HasPrefix(err.Error(), "sendFile: file '") {
		t.Errorf("missing file should fail: %v", err)
	}
	api.fail["/files.getUploadURLExternal"] = "not_allowed"
	if err := f.sendFile(c, "C9", fn); err == nil || !strings.Contains(err.Error(), "not_allowed") {
		t.Errorf("api error should be returned: %v", err)
	}
}

func TestSlackSendFileFromBuffer(t *testing.T) {
	api := slkNewFakeAPI(t)
	f := slkNewFilter(t, map[string]string{"to": "C1"})
	c := api.client("xoxb-1")
	if err := f.sendFileFromBuffer(c, "C3", "/some/dir/data.bin", []byte("xyz")); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	g := api.requests("/files.getUploadURLExternal")
	if len(g) != 1 || g[0].Form["filename"] != "data.bin" || g[0].Form["length"] != "3" {
		t.Errorf("wrong getUploadURLExternal: %+v", g)
	}
	if u := api.requests("/upload"); len(u) != 1 || u[0].Form["file:file"] != "data.bin=xyz" {
		t.Errorf("wrong upload: %+v", u)
	}
	if cu := api.requests("/files.completeUploadExternal"); len(cu) != 1 || cu[0].Form["channel_id"] != "C3" {
		t.Errorf("wrong complete: %+v", cu)
	}
	// empty buffer is refused by slack-go (size 0)
	err := f.sendFileFromBuffer(c, "C3", "empty.bin", []byte{})
	if err == nil || !strings.HasPrefix(err.Error(), "sendFile: file 'empty.bin'") {
		t.Errorf("empty buffer should fail: %v", err)
	}
}

func TestSlackDownloadFile(t *testing.T) {
	api := slkNewFakeAPI(t)
	f := slkNewFilter(t, map[string]string{"to": "C1"})
	c := api.client("xoxb-dl")

	buf, err := f.downloadFile(c, api.srv.URL+"/download", "")
	if err != nil || buf.String() != "file-content" {
		t.Fatalf("wrong download: %v %v", buf, err)
	}
	if r := api.requests("/download"); len(r) != 1 || r[0].Auth != "Bearer xoxb-dl" {
		t.Errorf("token should be sent as bearer: %+v", r)
	}

	fn := filepath.Join(t.TempDir(), "out.txt")
	if _, err := f.downloadFile(c, api.srv.URL+"/download", fn); err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if b, _ := os.ReadFile(fn); string(b) != "file-content" {
		t.Errorf("file not written: %q", b)
	}

	if _, err := f.downloadFile(c, api.srv.URL+"/download", filepath.Join(t.TempDir(), "nodir", "x")); err == nil || !strings.HasPrefix(err.Error(), "writing file") {
		t.Errorf("write error expected: %v", err)
	}
	if _, err := f.downloadFile(c, "", ""); err == nil || !strings.HasPrefix(err.Error(), "downloadFile: slack returned") {
		t.Errorf("empty url should fail: %v", err)
	}
	api.status["/download"] = http.StatusNotFound
	if _, err := f.downloadFile(c, api.srv.URL+"/download", ""); err == nil {
		t.Errorf("http error should fail")
	}
}

func TestSlackGetUserInfo(t *testing.T) {
	api := slkNewFakeAPI(t)
	f := slkNewFilter(t, map[string]string{"to": "C1"})
	u, err := f.getUserInfo(api.client("x"), "U77")
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	if u.ID != "U77" || u.Name != "alice" || u.Profile.Email != "alice@example.com" {
		t.Errorf("wrong user: %+v", u)
	}
}

func TestSlackDoFilterFakeAPI(t *testing.T) {
	api := slkNewFakeAPI(t)
	slkUseFakeAPI(t, api)
	dir := t.TempDir()
	upFile := filepath.Join(dir, "up.txt")
	_ = os.WriteFile(upFile, []byte("UP"), 0644)

	t.Run("SendMessageTemplateAndFeederToken", func(t *testing.T) {
		f := slkNewFilter(t, map[string]string{"to": "{{ .channel }}", "text": "Hi {{ .main }}"})
		m := data.NewMessageWithExtra("bob", map[string]interface{}{"channel": "C11", "slackfeeder.botToken": "xoxb-feeder"})
		ok, err := f.DoFilter(m)
		if !ok || err != nil {
			t.Fatalf("unexpected result %v %v", ok, err)
		}
		r := api.requests("/chat.postMessage")
		last := r[len(r)-1]
		if last.Form["channel"] != "C11" || last.Form["text"] != "Hi bob" {
			t.Errorf("wrong params: %v", last.Form)
		}
		if last.Auth != "Bearer xoxb-feeder" && last.Form["token"] != "xoxb-feeder" {
			t.Errorf("feeder token should be used: %+v", last)
		}
	})
	t.Run("SendMessageFromBytesTarget", func(t *testing.T) {
		f := slkNewFilter(t, map[string]string{"to": "C12", "target": "payload", "botToken": "xoxb-own"})
		m := data.NewMessageWithExtra("main", map[string]interface{}{"payload": []byte("raw bytes"), "slackfeeder.botToken": "other"})
		if ok, err := f.DoFilter(m); !ok || err != nil {
			t.Fatalf("unexpected result %v %v", ok, err)
		}
		r := api.requests("/chat.postMessage")
		last := r[len(r)-1]
		if last.Form["text"] != "raw bytes" || last.Form["channel"] != "C12" {
			t.Errorf("wrong params: %v", last.Form)
		}
		if last.Auth != "Bearer xoxb-own" && last.Form["token"] != "xoxb-own" {
			t.Errorf("configured botToken should win: %+v", last)
		}
	})
	t.Run("SendMessageDefaultMainTarget", func(t *testing.T) {
		f := slkNewFilter(t, map[string]string{"to": "C13", "botToken": "t"})
		if ok, err := f.DoFilter(data.NewMessage("main text")); !ok || err != nil {
			t.Fatalf("unexpected result %v %v", ok, err)
		}
		r := api.requests("/chat.postMessage")
		if r[len(r)-1].Form["text"] != "main text" {
			t.Errorf("wrong text: %v", r[len(r)-1].Form)
		}
		if f.target != "main" {
			t.Errorf("target should default to main")
		}
	})
	t.Run("SendMessageNotString", func(t *testing.T) {
		f := slkNewFilter(t, map[string]string{"to": "C13", "botToken": "t"})
		_, err := f.DoFilter(data.NewMessage(42))
		if err == nil || err.Error() != "received data is not a string" {
			t.Errorf("wrong error: %v", err)
		}
	})
	t.Run("SendMessageBlocks", func(t *testing.T) {
		f := slkNewFilter(t, map[string]string{"to": "C14", "botToken": "t", "blocks": "true"})
		if ok, err := f.DoFilter(data.NewMessage(`{"blocks":[{"type":"divider"}]}`)); !ok || err != nil {
			t.Fatalf("unexpected result %v %v", ok, err)
		}
		r := api.requests("/chat.postMessage")
		if !strings.Contains(r[len(r)-1].Form["blocks"], "divider") {
			t.Errorf("blocks not sent: %v", r[len(r)-1].Form)
		}
		if _, err := f.DoFilter(data.NewMessage("bad json")); err == nil {
			t.Errorf("invalid blocks should return error")
		}
	})
	t.Run("SendMessageAPIError", func(t *testing.T) {
		api.mu.Lock()
		api.fail["/chat.postMessage"] = "not_in_channel"
		api.mu.Unlock()
		defer func() { api.mu.Lock(); delete(api.fail, "/chat.postMessage"); api.mu.Unlock() }()
		f := slkNewFilter(t, map[string]string{"to": "C15", "botToken": "t"})
		ok, err := f.DoFilter(data.NewMessage("x"))
		if ok || err == nil || err.Error() != "sendMessage: slack returned: not_in_channel" {
			t.Errorf("wrong result %v %v", ok, err)
		}
	})
	t.Run("SendMessageTemplateErrors", func(t *testing.T) {
		f := slkNewFilter(t, map[string]string{"to": "{{ .main.Foo }}", "botToken": "t"})
		if _, err := f.DoFilter(data.NewMessage("x")); err == nil {
			t.Errorf("'to' template error expected")
		}
		f = slkNewFilter(t, map[string]string{"to": "C", "text": "{{ .main.Foo }}", "botToken": "t"})
		if _, err := f.DoFilter(data.NewMessage("x")); err == nil {
			t.Errorf("'text' template error expected")
		}
		f = slkNewFilter(t, map[string]string{"to": "C", "botToken": "t"})
		f.to = nil
		if _, err := f.DoFilter(data.NewMessage("x")); err == nil || err.Error() != "destination not specified (param to)" {
			t.Errorf("wrong error: %v", err)
		}
	})
	t.Run("SendFile", func(t *testing.T) {
		f := slkNewFilter(t, map[string]string{"action": "send_file", "to": "C20", "filename": "{{ .path }}", "botToken": "t"})
		m := data.NewMessageWithExtra("x", map[string]interface{}{"path": upFile})
		if ok, err := f.DoFilter(m); !ok || err != nil {
			t.Fatalf("unexpected result %v %v", ok, err)
		}
		cu := api.requests("/files.completeUploadExternal")
		if cu[len(cu)-1].Form["channel_id"] != "C20" {
			t.Errorf("wrong channel: %v", cu[len(cu)-1].Form)
		}
		u := api.requests("/upload")
		if u[len(u)-1].Form["file:file"] != "up.txt=UP" {
			t.Errorf("wrong upload: %v", u[len(u)-1].Form)
		}
		m = data.NewMessageWithExtra("x", map[string]interface{}{"path": filepath.Join(dir, "nope")})
		if ok, err := f.DoFilter(m); ok || err == nil {
			t.Errorf("missing file should fail")
		}
	})
	t.Run("SendFileErrors", func(t *testing.T) {
		f := slkNewFilter(t, map[string]string{"action": "send_file", "to": "{{ .main.Foo }}", "filename": "x", "botToken": "t"})
		if _, err := f.DoFilter(data.NewMessage("x")); err == nil {
			t.Errorf("'to' template error expected")
		}
		f = slkNewFilter(t, map[string]string{"action": "send_file", "to": "C", "filename": "{{ .main.Foo }}", "botToken": "t"})
		if _, err := f.DoFilter(data.NewMessage("x")); err == nil {
			t.Errorf("'filename' template error expected")
		}
		f.to = nil
		if _, err := f.DoFilter(data.NewMessage("x")); err == nil || err.Error() != "destination not specified (param to)" {
			t.Errorf("wrong error: %v", err)
		}
		// neither filename nor target: nothing is sent, the message passes
		f = slkNewFilter(t, map[string]string{"action": "send_file", "to": "C", "botToken": "t"})
		before := len(api.requests("/files.getUploadURLExternal"))
		if ok, err := f.DoFilter(data.NewMessage("x")); !ok || err != nil {
			t.Errorf("unexpected result %v %v", ok, err)
		}
		if len(api.requests("/files.getUploadURLExternal")) != before {
			t.Errorf("no upload expected")
		}
	})
	t.Run("SendFileFromTargetIsUnreachable", func(t *testing.T) {
		// BUG: with 'target' and without 'filename' the local filename is always empty,
		// so the buffer upload branch can never be reached.
		f := slkNewFilter(t, map[string]string{"action": "send_file", "to": "C", "target": "buf", "botToken": "t"})
		m := data.NewMessageWithExtra("x", map[string]interface{}{"buf": []byte("data")})
		ok, err := f.DoFilter(m)
		if ok || err == nil || err.Error() != "filename parameter has to be specified if target is used" {
			t.Errorf("wrong result %v %v", ok, err)
		}
	})
	t.Run("DownloadFileFromURLParam", func(t *testing.T) {
		out := filepath.Join(dir, "dl.txt")
		f := slkNewFilter(t, map[string]string{"action": "download_file", "url": "{{ .base }}/download", "filename": out, "botToken": "xoxb-d"})
		m := data.NewMessageWithExtra("x", map[string]interface{}{"base": api.srv.URL})
		ok, err := f.DoFilter(m)
		if !ok || err != nil {
			t.Fatalf("unexpected result %v %v", ok, err)
		}
		if b, ok := m.GetMessage().([]byte); !ok || string(b) != "file-content" {
			t.Errorf("main should be the downloaded content: %#v", m.GetMessage())
		}
		if b, _ := os.ReadFile(out); string(b) != "file-content" {
			t.Errorf("file not written: %q", b)
		}
	})
	t.Run("DownloadFileFromDefaultTarget", func(t *testing.T) {
		f := slkNewFilter(t, map[string]string{"action": "download_file", "botToken": "t"})
		m := data.NewMessageWithExtra("x", map[string]interface{}{"urlprivate": api.srv.URL + "/download"})
		if ok, err := f.DoFilter(m); !ok || err != nil {
			t.Fatalf("unexpected result %v %v", ok, err)
		}
		if b, _ := m.GetMessage().([]byte); string(b) != "file-content" {
			t.Errorf("wrong main: %#v", m.GetMessage())
		}
		// missing url target: filtered out without error
		if ok, err := f.DoFilter(data.NewMessage("x")); ok || err != nil {
			t.Errorf("expected false,nil got %v %v", ok, err)
		}
		f = slkNewFilter(t, map[string]string{"action": "download_file", "target": "myurl", "botToken": "t"})
		m = data.NewMessageWithExtra("x", map[string]interface{}{"myurl": api.srv.URL + "/download"})
		if ok, err := f.DoFilter(m); !ok || err != nil {
			t.Errorf("custom target should work: %v %v", ok, err)
		}
	})
	t.Run("DownloadFileErrors", func(t *testing.T) {
		f := slkNewFilter(t, map[string]string{"action": "download_file", "url": "{{ .main.Foo }}", "botToken": "t"})
		if _, err := f.DoFilter(data.NewMessage("x")); err == nil {
			t.Errorf("url template error expected")
		}
		f = slkNewFilter(t, map[string]string{"action": "download_file", "url": api.srv.URL + "/download", "filename": "{{ .main.Foo }}", "botToken": "t"})
		if _, err := f.DoFilter(data.NewMessage("x")); err == nil {
			t.Errorf("filename template error expected")
		}
		f = slkNewFilter(t, map[string]string{"action": "download_file", "url": "", "botToken": "t"})
		if ok, err := f.DoFilter(data.NewMessage("x")); ok || err == nil {
			t.Errorf("empty url should fail")
		}
	})
	t.Run("UserInfo", func(t *testing.T) {
		f := slkNewFilter(t, map[string]string{"action": "user_info", "botToken": "t"})
		m := data.NewMessageWithExtra("x", map[string]interface{}{"user": "U55"})
		if ok, err := f.DoFilter(m); !ok || err != nil {
			t.Fatalf("unexpected result %v %v", ok, err)
		}
		if r := api.requests("/users.info"); r[len(r)-1].Form["user"] != "U55" {
			t.Errorf("wrong user requested: %v", r[len(r)-1].Form)
		}
		e := m.GetExtra()
		if e["user_id"] != "U55" || e["user_name"] != "alice" || e["user_realname"] != "Alice A" ||
			e["user_isadmin"] != "true" || e["user_profile_email"] != "alice@example.com" {
			t.Errorf("user fields not set: %v", e)
		}
		// no user target: passes without call
		if ok, err := f.DoFilter(data.NewMessage("x")); !ok || err != nil {
			t.Errorf("unexpected result %v %v", ok, err)
		}
		api.mu.Lock()
		api.fail["/users.info"] = "user_not_found"
		api.mu.Unlock()
		f = slkNewFilter(t, map[string]string{"action": "user_info", "target": "who", "botToken": "t"})
		ok, err := f.DoFilter(data.NewMessageWithExtra("x", map[string]interface{}{"who": "U0"}))
		if ok || err == nil || err.Error() != "get_user_info: user_not_found" {
			t.Errorf("wrong result %v %v", ok, err)
		}
	})
}
