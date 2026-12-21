package filters

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Matrix86/driplane/data"
)

func TestNewHTTPFilter(t *testing.T) {
	filter, err := NewHTTPFilter(map[string]string{
		"url":     "http://example.com",
		"method":  "POST",
		"status":  "200",
		"headers": `{"X-Custom":"value"}`,
		"data":    `{"key":"val"}`,
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f, ok := filter.(*HTTP)
	if !ok {
		t.Fatal("cannot cast to *HTTP")
	}
	if f.method != "POST" {
		t.Errorf("expected method 'POST', got '%s'", f.method)
	}
	if f.checkStatus != 200 {
		t.Errorf("expected checkStatus 200, got %d", f.checkStatus)
	}
	if v, ok := f.headers["X-Custom"]; !ok || v != "value" {
		t.Errorf("expected header X-Custom=value, got '%v'", f.headers)
	}
	if _, ok := f.dataPost["key"]; !ok {
		t.Errorf("expected dataPost key 'key'")
	}
}

func TestNewHTTPFilterDefaults(t *testing.T) {
	filter, err := NewHTTPFilter(map[string]string{
		"url": "http://example.com",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*HTTP)
	if f.method != "GET" {
		t.Errorf("default method should be 'GET', got '%s'", f.method)
	}
	if f.checkStatus != 0 {
		t.Errorf("default checkStatus should be 0, got %d", f.checkStatus)
	}
	if f.textOnly {
		t.Errorf("default textOnly should be false")
	}
}

func TestNewHTTPFilterTextOnly(t *testing.T) {
	filter, err := NewHTTPFilter(map[string]string{
		"url":       "http://example.com",
		"text_only": "true",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*HTTP)
	if !f.textOnly {
		t.Errorf("expected textOnly to be true")
	}
}

func TestNewHTTPFilterInvalidStatus(t *testing.T) {
	_, err := NewHTTPFilter(map[string]string{
		"url":    "http://example.com",
		"status": "notanumber",
	})
	if err == nil {
		t.Errorf("expected error for invalid status")
	}
}

func TestNewHTTPFilterInvalidHeaders(t *testing.T) {
	_, err := NewHTTPFilter(map[string]string{
		"url":     "http://example.com",
		"headers": "invalid json",
	})
	if err == nil {
		t.Errorf("expected error for invalid headers JSON")
	}
}

func TestNewHTTPFilterInvalidData(t *testing.T) {
	_, err := NewHTTPFilter(map[string]string{
		"url":  "http://example.com",
		"data": "invalid json",
	})
	if err == nil {
		t.Errorf("expected error for invalid data JSON")
	}
}

func TestNewHTTPFilterRawData(t *testing.T) {
	filter, err := NewHTTPFilter(map[string]string{
		"url":     "http://example.com",
		"rawData": `{"raw":"body"}`,
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*HTTP)
	if f.rawData == nil {
		t.Errorf("expected rawData template to be set")
	}
}

func TestNewHTTPFilterDownloadTo(t *testing.T) {
	filter, err := NewHTTPFilter(map[string]string{
		"url":         "http://example.com",
		"download_to": "/tmp/{{.main}}",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*HTTP)
	if f.downloadTo == nil {
		t.Errorf("expected downloadTo template to be set")
	}
}

func TestHTTPDoFilterGET(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("expected GET, got %s", r.Method)
		}
		fmt.Fprint(w, "response body")
	}))
	defer ts.Close()

	filter, err := NewHTTPFilter(map[string]string{
		"url": ts.URL,
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*HTTP)
	msg := data.NewMessage("test")
	ok, err := f.DoFilter(msg)
	if err != nil {
		t.Fatalf("DoFilter returned error: %s", err)
	}
	if !ok {
		t.Errorf("DoFilter should return true")
	}
	// The body is returned as []byte
	if body, ok := msg.GetMessage().([]byte); ok {
		if string(body) != "response body" {
			t.Errorf("expected body 'response body', got '%s'", string(body))
		}
	} else {
		t.Errorf("expected []byte message, got %T", msg.GetMessage())
	}
}

func TestHTTPDoFilterPOSTWithData(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("expected POST, got %s", r.Method)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("failed to read body: %s", err)
		}
		values, err := url.ParseQuery(string(body))
		if err != nil {
			t.Errorf("failed to parse body as form values: %s", err)
		}
		if values.Get("key") != "value" {
			t.Errorf("expected form key=value, got '%s'", values.Get("key"))
		}
		fmt.Fprint(w, "post response")
	}))
	defer ts.Close()

	filter, err := NewHTTPFilter(map[string]string{
		"url":    ts.URL,
		"method": "POST",
		"data":   `{"key":"value"}`,
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*HTTP)
	msg := data.NewMessage("test")
	ok, err := f.DoFilter(msg)
	if err != nil {
		t.Fatalf("DoFilter returned error: %s", err)
	}
	if !ok {
		t.Errorf("DoFilter should return true")
	}
}

func TestHTTPDoFilterWithHeaders(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test") != "hello" {
			t.Errorf("expected X-Test header 'hello', got '%s'", r.Header.Get("X-Test"))
		}
		fmt.Fprint(w, "ok")
	}))
	defer ts.Close()

	filter, err := NewHTTPFilter(map[string]string{
		"url":     ts.URL,
		"headers": `{"X-Test":"hello"}`,
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*HTTP)
	msg := data.NewMessage("test")
	_, err = f.DoFilter(msg)
	if err != nil {
		t.Fatalf("DoFilter returned error: %s", err)
	}
}

func TestHTTPDoFilterCheckStatusMatch(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		fmt.Fprint(w, "ok")
	}))
	defer ts.Close()

	filter, _ := NewHTTPFilter(map[string]string{
		"url":    ts.URL,
		"status": "200",
	})
	f := filter.(*HTTP)
	msg := data.NewMessage("test")
	ok, err := f.DoFilter(msg)
	if err != nil {
		t.Fatalf("DoFilter returned error: %s", err)
	}
	if !ok {
		t.Errorf("DoFilter should return true when status matches")
	}
}

func TestHTTPDoFilterCheckStatusMismatch(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
	}))
	defer ts.Close()

	filter, _ := NewHTTPFilter(map[string]string{
		"url":    ts.URL,
		"status": "200",
	})
	f := filter.(*HTTP)
	msg := data.NewMessage("test")
	ok, err := f.DoFilter(msg)
	if err == nil {
		t.Errorf("expected error when status doesn't match")
	}
	if ok {
		t.Errorf("DoFilter should return false when status doesn't match")
	}
}

func TestHTTPDoFilterTextOnly(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><body><p>hello world</p></body></html>")
	}))
	defer ts.Close()

	filter, _ := NewHTTPFilter(map[string]string{
		"url":       ts.URL,
		"text_only": "true",
	})
	f := filter.(*HTTP)
	msg := data.NewMessage("test")
	ok, err := f.DoFilter(msg)
	if err != nil {
		t.Fatalf("DoFilter returned error: %s", err)
	}
	if !ok {
		t.Errorf("DoFilter should return true")
	}
	// Result should be plain text (string), not contain HTML tags
	result := fmt.Sprintf("%v", msg.GetMessage())
	if len(result) == 0 {
		t.Errorf("expected non-empty text result")
	}
}

func TestHTTPDoFilterURLTemplate(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "templated")
	}))
	defer ts.Close()

	filter, err := NewHTTPFilter(map[string]string{
		"url": ts.URL + "/{{.main}}",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*HTTP)
	msg := data.NewMessage("page")
	ok, err := f.DoFilter(msg)
	if err != nil {
		t.Fatalf("DoFilter returned error: %s", err)
	}
	if !ok {
		t.Errorf("DoFilter should return true")
	}
}

func TestHTTPDoFilterInvalidURL(t *testing.T) {
	filter, _ := NewHTTPFilter(map[string]string{
		"url": "http://127.0.0.1:1/invalid",
	})
	f := filter.(*HTTP)
	msg := data.NewMessage("test")
	ok, err := f.DoFilter(msg)
	if err == nil {
		t.Errorf("expected error for unreachable URL")
	}
	if ok {
		t.Errorf("DoFilter should return false for unreachable URL")
	}
}

func TestHTTPFilterSprigFunctions(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "ok")
	}))
	defer ts.Close()

	filter, err := NewHTTPFilter(map[string]string{
		"url": ts.URL + "/{{ .main | lower }}",
	})
	if err != nil {
		t.Fatalf("constructor should accept sprig functions: %s", err)
	}

	f := filter.(*HTTP)
	msg := data.NewMessage("PATH")
	ok, err := f.DoFilter(msg)
	if err != nil {
		t.Fatalf("DoFilter returned error: %s", err)
	}
	if !ok {
		t.Error("DoFilter should return true")
	}
}

func TestHTTPOnEvent(t *testing.T) {
	filter, _ := NewHTTPFilter(map[string]string{"url": "http://example.com"})
	f := filter.(*HTTP)
	f.OnEvent(&data.Event{})
}

func TestHTTPFilterRegistered(t *testing.T) {
	if _, ok := filterFactories["httpfilter"]; !ok {
		t.Errorf("http filter should be registered as 'httpfilter'")
	}
}

func TestNewHTTPFilterInvalidTemplates(t *testing.T) {
	cases := map[string]map[string]string{
		"url":         {"url": "{{ .unclosed"},
		"download_to": {"url": "http://x", "download_to": "{{ .unclosed"},
		"data":        {"url": "http://x", "data": `{"k":"{{ .unclosed"}`},
		"rawData":     {"url": "http://x", "rawData": "{{ .unclosed"},
	}
	for name, params := range cases {
		if _, err := NewHTTPFilter(params); err == nil {
			t.Errorf("%s: expected template parse error", name)
		}
	}
}

func TestNewHTTPFilterCookies(t *testing.T) {
	if _, err := NewHTTPFilter(map[string]string{"url": "http://x", "cookies": filepath.Join(t.TempDir(), "missing.json")}); err == nil {
		t.Errorf("expected error for missing cookie file")
	}

	bad := filepath.Join(t.TempDir(), "bad.json")
	os.WriteFile(bad, []byte("not json"), 0600)
	if _, err := NewHTTPFilter(map[string]string{"url": "http://x", "cookies": bad}); err == nil {
		t.Errorf("expected error for malformed cookie file")
	}

	var gotCookies []*http.Cookie
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCookies = r.Cookies()
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()

	good := filepath.Join(t.TempDir(), "cookies.json")
	os.WriteFile(good, []byte(`[{"name":"sid","value":"abc","path":"/"},{"name":"lang","value":"it","path":"/"}]`), 0600)
	filter, err := NewHTTPFilter(map[string]string{"url": srv.URL, "cookies": good})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}
	f := filter.(*HTTP)
	if f.cookieFile != good || len(f.cookies) != 2 {
		t.Fatalf("cookies not loaded: file=%q n=%d", f.cookieFile, len(f.cookies))
	}
	ok, err := f.DoFilter(data.NewMessage("x"))
	if !ok || err != nil {
		t.Fatalf("DoFilter: %v %v", ok, err)
	}
	if len(gotCookies) != 2 || gotCookies[0].Name != "sid" || gotCookies[0].Value != "abc" || gotCookies[1].Name != "lang" {
		t.Fatalf("server received cookies %v", gotCookies)
	}
}

func TestHTTPDoFilterRenderErrors(t *testing.T) {
	cases := map[string]map[string]string{
		"url":     {"url": `{{ fail "boom" }}`},
		"data":    {"url": "http://127.0.0.1:1/", "method": "POST", "data": `{"k":"{{ fail \"boom\" }}"}`},
		"rawData": {"url": "http://127.0.0.1:1/", "method": "POST", "rawData": `{{ fail "boom" }}`},
	}
	for name, params := range cases {
		filter, err := NewHTTPFilter(params)
		if err != nil {
			t.Fatalf("%s: constructor returned error: %s", name, err)
		}
		ok, err := filter.(*HTTP).DoFilter(data.NewMessage("x"))
		if ok || err == nil || !strings.Contains(err.Error(), "boom") {
			t.Errorf("%s: expected render error, got (%v,%v)", name, ok, err)
		}
	}
}

func TestHTTPDoFilterInvalidMethod(t *testing.T) {
	filter, err := NewHTTPFilter(map[string]string{"url": "http://127.0.0.1:1/", "method": "BAD METHOD"})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}
	ok, err := filter.(*HTTP).DoFilter(data.NewMessage("x"))
	if ok || err == nil {
		t.Fatalf("expected NewRequest error, got (%v,%v)", ok, err)
	}
}

func TestHTTPDoFilterRawData(t *testing.T) {
	var gotBody, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody, gotMethod = string(b), r.Method
		fmt.Fprint(w, "done")
	}))
	defer srv.Close()

	filter, err := NewHTTPFilter(map[string]string{"url": srv.URL, "method": "PUT", "rawData": `{"msg":"{{ .main }}"}`})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}
	msg := data.NewMessage("hello")
	ok, err := filter.(*HTTP).DoFilter(msg)
	if !ok || err != nil {
		t.Fatalf("DoFilter: %v %v", ok, err)
	}
	if gotMethod != "PUT" || gotBody != `{"msg":"hello"}` {
		t.Fatalf("server got %s %q", gotMethod, gotBody)
	}
	if string(msg.GetMessage().([]byte)) != "done" {
		t.Fatalf("main: %v", msg.GetMessage())
	}
}

func TestHTTPDoFilterDownloadTo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "file-content")
	}))
	defer srv.Close()
	dir := t.TempDir()

	filter, err := NewHTTPFilter(map[string]string{"url": srv.URL, "download_to": dir + "/{{ .name }}"})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}
	msg := data.NewMessageWithExtra("orig", map[string]interface{}{"name": "out.txt"})
	ok, err := filter.(*HTTP).DoFilter(msg)
	if !ok || err != nil {
		t.Fatalf("DoFilter: %v %v", ok, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "out.txt"))
	if err != nil || string(b) != "file-content" {
		t.Fatalf("downloaded file: %q %v", b, err)
	}
	if msg.GetMessage() != "orig" {
		t.Fatalf("main must be untouched when downloading, got %v", msg.GetMessage())
	}

	// download_to render error.
	filter, _ = NewHTTPFilter(map[string]string{"url": srv.URL, "download_to": `{{ fail "boom" }}`})
	if ok, err := filter.(*HTTP).DoFilter(data.NewMessage("x")); ok || err == nil {
		t.Errorf("expected render error, got (%v,%v)", ok, err)
	}

	// download_to points to a directory: os.Create fails.
	filter, _ = NewHTTPFilter(map[string]string{"url": srv.URL, "download_to": dir})
	if ok, err := filter.(*HTTP).DoFilter(data.NewMessage("x")); ok || err == nil {
		t.Errorf("expected create error, got (%v,%v)", ok, err)
	}
}

// xtTruncatedServer replies 200 with a Content-Length larger than the body and
// then closes the connection, so reading the body fails.
func xtTruncatedServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\nshort")
		buf.Flush()
		conn.Close()
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestHTTPDoFilterDownloadTruncated(t *testing.T) {
	srv := xtTruncatedServer(t)
	out := filepath.Join(t.TempDir(), "out.bin")
	filter, _ := NewHTTPFilter(map[string]string{"url": srv.URL, "download_to": out})
	if ok, err := filter.(*HTTP).DoFilter(data.NewMessage("x")); ok || err == nil {
		t.Errorf("expected copy error, got (%v,%v)", ok, err)
	}
}

func TestHTTPDoFilterReadBodyError(t *testing.T) {
	srv := xtTruncatedServer(t)
	filter, _ := NewHTTPFilter(map[string]string{"url": srv.URL})
	msg := data.NewMessage("x")
	ok, err := filter.(*HTTP).DoFilter(msg)
	if !ok || err != nil {
		t.Fatalf("DoFilter: %v %v", ok, err)
	}
	// readBody swallows the error and returns an empty string.
	if msg.GetMessage() != "" {
		t.Fatalf("expected empty main on body read error, got %v", msg.GetMessage())
	}
}
