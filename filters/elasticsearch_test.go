package filters

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Matrix86/driplane/data"
)

func TestNewElasticSearchFilter(t *testing.T) {
	filter, err := NewElasticSearchFilter(map[string]string{
		"address":  "http://localhost:9200",
		"username": "elastic",
		"password": "secret",
		"index":    "test-index",
		"target":   "main",
		"retries":  "3",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f, ok := filter.(*ElasticSearch)
	if !ok {
		t.Fatal("cannot cast to *ElasticSearch")
	}
	if f.address != "http://localhost:9200" {
		t.Errorf("expected address 'http://localhost:9200', got '%s'", f.address)
	}
	if f.username != "elastic" {
		t.Errorf("expected username 'elastic', got '%s'", f.username)
	}
	if f.password != "secret" {
		t.Errorf("expected password 'secret', got '%s'", f.password)
	}
	if f.index != "test-index" {
		t.Errorf("expected index 'test-index', got '%s'", f.index)
	}
	if f.target != "main" {
		t.Errorf("expected target 'main', got '%s'", f.target)
	}
	if f.retries != 3 {
		t.Errorf("expected retries 3, got %d", f.retries)
	}
}

func TestNewElasticSearchFilterDefaults(t *testing.T) {
	filter, err := NewElasticSearchFilter(map[string]string{})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*ElasticSearch)
	if f.address != "localhost:9200" {
		t.Errorf("default address should be 'localhost:9200', got '%s'", f.address)
	}
	if f.retries != 1 {
		t.Errorf("default retries should be 1, got %d", f.retries)
	}
	if f.target != "main" {
		t.Errorf("default target should be 'main', got '%s'", f.target)
	}
}

func TestNewElasticSearchFilterInvalidRetries(t *testing.T) {
	_, err := NewElasticSearchFilter(map[string]string{
		"retries": "notanumber",
	})
	if err == nil {
		t.Errorf("expected error for invalid retries value")
	}
}

func TestElasticSearchDoFilterNoClient(t *testing.T) {
	filter, _ := NewElasticSearchFilter(map[string]string{
		"address": "http://127.0.0.1:1",
		"retries": "1",
		"index":   "test",
	})

	f := filter.(*ElasticSearch)
	msg := data.NewMessage(`{"key":"value"}`)
	// DoFilter should fail because it can't connect
	_, err := f.DoFilter(msg)
	if err == nil {
		t.Errorf("expected error when ES is not reachable")
	}
}

func TestElasticSearchOnEvent(t *testing.T) {
	filter, _ := NewElasticSearchFilter(map[string]string{})
	f := filter.(*ElasticSearch)
	// OnEvent is a no-op; just ensure no panic
	f.OnEvent(&data.Event{})
}

func TestElasticSearchFilterRegistered(t *testing.T) {
	if _, ok := filterFactories["elasticsearchfilter"]; !ok {
		t.Errorf("elasticsearch filter should be registered as 'elasticsearchfilter'")
	}
}

type xtESRequest struct {
	method, path, query, body string
}

// xtFakeES emulates the subset of the Elasticsearch 7.x API used by the filter.
// infoStatus/indexStatus control the reply codes of GET / and the index call.
func xtFakeES(t *testing.T, infoStatus, indexStatus int) (*httptest.Server, *[]xtESRequest, *sync.Mutex) {
	var mu sync.Mutex
	reqs := []xtESRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		reqs = append(reqs, xtESRequest{r.Method, r.URL.Path, r.URL.RawQuery, string(b)})
		mu.Unlock()
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/" {
			w.WriteHeader(infoStatus)
			io.WriteString(w, `{"name":"xt","cluster_name":"xt","version":{"number":"7.17.0","build_flavor":"default"},"tagline":"You Know, for Search"}`)
			return
		}
		w.WriteHeader(indexStatus)
		io.WriteString(w, `{"result":"created"}`)
	}))
	t.Cleanup(srv.Close)
	return srv, &reqs, &mu
}

func TestElasticSearchDoFilterIndexes(t *testing.T) {
	srv, reqs, mu := xtFakeES(t, http.StatusOK, http.StatusCreated)
	filter, _ := NewElasticSearchFilter(map[string]string{"address": srv.URL, "index": "events", "target": "doc"})
	f := filter.(*ElasticSearch)

	doc := `{"key":"value"}`
	msg := data.NewMessageWithExtra("orig", map[string]interface{}{"doc": doc})
	ok, err := f.DoFilter(msg)
	if !ok || err != nil {
		t.Fatalf("DoFilter: %v %v", ok, err)
	}
	wantID := fmt.Sprintf("%x", sha256.Sum256([]byte(doc)))
	if msg.GetMessage() != wantID {
		t.Fatalf("main should be the document id %s, got %v", wantID, msg.GetMessage())
	}
	mu.Lock()
	defer mu.Unlock()
	var idx *xtESRequest
	for i := range *reqs {
		if (*reqs)[i].path != "/" {
			idx = &(*reqs)[i]
		}
	}
	if idx == nil {
		t.Fatalf("no index request received: %+v", *reqs)
	}
	if idx.method != http.MethodPut || idx.path != "/events/_doc/"+wantID || idx.body != doc || !strings.Contains(idx.query, "refresh=true") {
		t.Fatalf("unexpected index request: %+v", *idx)
	}
}

func TestElasticSearchDoFilterIndexError(t *testing.T) {
	srv, _, _ := xtFakeES(t, http.StatusOK, http.StatusBadRequest)
	filter, _ := NewElasticSearchFilter(map[string]string{"address": srv.URL, "index": "events"})
	msg := data.NewMessage(`{"a":1}`)
	ok, err := filter.(*ElasticSearch).DoFilter(msg)
	if !ok || err == nil || !strings.Contains(err.Error(), "could not index document") {
		t.Fatalf("expected index error, got (%v,%v)", ok, err)
	}
	if msg.GetMessage() != `{"a":1}` {
		t.Fatalf("main must be untouched on error, got %v", msg.GetMessage())
	}
}

func TestElasticSearchDoFilterInfoError(t *testing.T) {
	srv, _, _ := xtFakeES(t, http.StatusUnauthorized, http.StatusCreated)
	filter, _ := NewElasticSearchFilter(map[string]string{"address": srv.URL, "index": "events"})
	ok, err := filter.(*ElasticSearch).DoFilter(data.NewMessage(`{}`))
	if !ok || err == nil {
		t.Fatalf("expected connect error, got (%v,%v)", ok, err)
	}
}

func TestElasticSearchDoFilterBadAddress(t *testing.T) {
	filter, _ := NewElasticSearchFilter(map[string]string{"address": "http://[::1", "index": "events"})
	ok, err := filter.(*ElasticSearch).DoFilter(data.NewMessage(`{}`))
	if !ok || err == nil || !strings.Contains(err.Error(), "error creating ES client") {
		t.Fatalf("expected client creation error, got (%v,%v)", ok, err)
	}
}

func TestElasticSearchDoFilterServerGone(t *testing.T) {
	srv, _, _ := xtFakeES(t, http.StatusOK, http.StatusCreated)
	filter, _ := NewElasticSearchFilter(map[string]string{"address": srv.URL, "index": "events"})
	f := filter.(*ElasticSearch)
	if ok, err := f.DoFilter(data.NewMessage(`{"first":1}`)); !ok || err != nil {
		t.Fatalf("first DoFilter: %v %v", ok, err)
	}
	srv.Close()
	ok, err := f.DoFilter(data.NewMessage(`{"second":2}`))
	if !ok || err == nil || !strings.Contains(err.Error(), "could not save document") {
		t.Fatalf("expected transport error, got (%v,%v)", ok, err)
	}
}
