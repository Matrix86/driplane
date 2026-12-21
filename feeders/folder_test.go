package feeders

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Matrix86/cloudwatcher"
	"github.com/Matrix86/driplane/data"
	"github.com/asaskevich/EventBus"
)

// ---------- helpers ----------

// newTestFolder creates a Folder feeder wired to an EventBus so Propagate works.
func newTestFolder(conf map[string]string) (*Folder, chan *data.Message, error) {
	feeder, err := NewFolderFeeder(conf)
	if err != nil {
		return nil, nil, err
	}

	f, ok := feeder.(*Folder)
	if !ok {
		return nil, nil, fmt.Errorf("cannot cast to *Folder")
	}

	bus := EventBus.New()
	f.setBus(bus)
	f.setName("folderfeeder")
	f.setID(1)

	received := make(chan *data.Message, 50)
	bus.Subscribe(f.GetIdentifier(), func(msg *data.Message) {
		received <- msg
	})

	return f, received, nil
}

// ---------- constructor tests ----------

func TestNewFolderFeederLocal(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "folderfeeder_test_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	feeder, err := NewFolderFeeder(map[string]string{
		"folder.name": tmpDir,
		"folder.type": "local",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f, ok := feeder.(*Folder)
	if !ok {
		t.Fatal("cannot cast to *Folder")
	}
	if f.serviceName != "local" {
		t.Errorf("expected serviceName 'local', got '%s'", f.serviceName)
	}
	if f.folderName == "" {
		t.Errorf("expected folderName to be set")
	}
	if f.watcher == nil {
		t.Errorf("expected watcher to be initialized")
	}
}

func TestNewFolderFeederDefaults(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "folderfeeder_defaults_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	feeder, err := NewFolderFeeder(map[string]string{
		"folder.name": tmpDir,
		"folder.type": "local",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := feeder.(*Folder)
	if f.frequency != 2*time.Second {
		t.Errorf("default frequency should be 2s, got '%s'", f.frequency)
	}
}

func TestNewFolderFeederCustomFreq(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "folderfeeder_freq_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	feeder, err := NewFolderFeeder(map[string]string{
		"folder.name": tmpDir,
		"folder.type": "local",
		"folder.freq": "10s",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := feeder.(*Folder)
	if f.frequency != 10*time.Second {
		t.Errorf("expected frequency 10s, got '%s'", f.frequency)
	}
}

func TestNewFolderFeederInvalidFreq(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "folderfeeder_badfreq_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	_, err = NewFolderFeeder(map[string]string{
		"folder.name": tmpDir,
		"folder.type": "local",
		"folder.freq": "notaduration",
	})
	if err == nil {
		t.Errorf("expected error for invalid frequency")
	}
}

func TestNewFolderFeederInvalidServiceType(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "folderfeeder_badtype_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	_, err = NewFolderFeeder(map[string]string{
		"folder.name": tmpDir,
		"folder.type": "nonexistent_service_type",
	})
	if err == nil {
		t.Errorf("expected error for unknown service type")
	}
}

func TestNewFolderFeederLocalAbsPath(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "folderfeeder_abs_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	feeder, err := NewFolderFeeder(map[string]string{
		"folder.name": tmpDir,
		"folder.type": "local",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := feeder.(*Folder)
	// For local type, the path should be absolute
	if len(f.folderName) == 0 || f.folderName[0] != '/' {
		t.Errorf("expected absolute path for local watcher, got '%s'", f.folderName)
	}
}

func TestNewFolderFeederExtraConfig(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "folderfeeder_extra_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	feeder, err := NewFolderFeeder(map[string]string{
		"folder.name":       tmpDir,
		"folder.type":       "local",
		"folder.customkey1": "val1",
		"folder.customkey2": "val2",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := feeder.(*Folder)
	if v, ok := f.watcherConfig["customkey1"]; !ok || v != "val1" {
		t.Errorf("expected watcherConfig['customkey1'] = 'val1', got '%v'", v)
	}
	if v, ok := f.watcherConfig["customkey2"]; !ok || v != "val2" {
		t.Errorf("expected watcherConfig['customkey2'] = 'val2', got '%v'", v)
	}
}

// ---------- Start / Stop ----------

func TestFolderStartStop(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "folderfeeder_startstop_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	f, _, err := newTestFolder(map[string]string{
		"folder.name": tmpDir,
		"folder.type": "local",
	})
	if err != nil {
		t.Fatalf("setup failed: %s", err)
	}

	f.Start()
	if !f.isRunning.Load() {
		t.Errorf("feeder should be running after Start()")
	}

	time.Sleep(200 * time.Millisecond)

	f.Stop()
	if f.isRunning.Load() {
		t.Errorf("feeder should not be running after Stop()")
	}
}

// ---------- file event propagation ----------

func TestFolderPropagatesOnFileCreate(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "folderfeeder_event_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	f, received, err := newTestFolder(map[string]string{
		"folder.name": tmpDir,
		"folder.type": "local",
	})
	if err != nil {
		t.Fatalf("setup failed: %s", err)
	}

	f.Start()
	defer f.Stop()

	// Give the watcher time to initialize
	time.Sleep(500 * time.Millisecond)

	// Create a file in the watched folder
	tmpFile, err := os.CreateTemp(tmpDir, "event_*.txt")
	if err != nil {
		t.Fatalf("cannot create temp file: %s", err)
	}
	tmpFile.WriteString("hello\n")
	tmpFile.Close()

	select {
	case msg := <-received:
		main := msg.GetMessage()
		if main == nil || main == "" {
			t.Errorf("expected non-empty main message on file create event")
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for folder event")
	}
}

// ---------- OnEvent ----------

func TestFolderOnEvent(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "folderfeeder_onevent_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	f, _, err := newTestFolder(map[string]string{
		"folder.name": tmpDir,
		"folder.type": "local",
	})
	if err != nil {
		t.Fatalf("setup failed: %s", err)
	}

	// OnEvent is a no-op; just verify it doesn't panic
	f.OnEvent(&data.Event{})
}

// ---------- init registration ----------

func TestFolderFeederRegistered(t *testing.T) {
	if _, ok := feederFactories["folderfeeder"]; !ok {
		t.Errorf("folder feeder should be registered as 'folderfeeder'")
	}
}

// ---------- fake watcher driven tests ----------

// xtFakeWatcher is an in-memory cloudwatcher.Watcher used to drive the
// Folder event loop deterministically.
type xtFakeWatcher struct {
	events chan cloudwatcher.Event
	errors chan error
	closed chan struct{}
}

func xtNewFakeWatcher() *xtFakeWatcher {
	return &xtFakeWatcher{
		events: make(chan cloudwatcher.Event, 10),
		errors: make(chan error, 10),
		closed: make(chan struct{}, 1),
	}
}

func (w *xtFakeWatcher) Start() error                       { return nil }
func (w *xtFakeWatcher) SetConfig(map[string]string) error  { return nil }
func (w *xtFakeWatcher) Close()                             { w.closed <- struct{}{} }
func (w *xtFakeWatcher) GetEvents() chan cloudwatcher.Event { return w.events }
func (w *xtFakeWatcher) GetErrors() chan error              { return w.errors }

func xtFolderWithFake(t *testing.T, service string, watcherConfig map[string]string) (*Folder, *xtFakeWatcher, chan *data.Message) {
	t.Helper()
	f, received, err := newTestFolder(map[string]string{"folder.name": t.TempDir(), "folder.type": "local"})
	if err != nil {
		t.Fatalf("setup failed: %s", err)
	}
	fw := xtNewFakeWatcher()
	f.watcher = fw
	f.serviceName = service
	for k, v := range watcherConfig {
		f.watcherConfig[k] = v
	}
	return f, fw, received
}

func xtFolderRecv(t *testing.T, ch chan *data.Message) *data.Message {
	t.Helper()
	select {
	case m := <-ch:
		return m
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for folder message")
	}
	return nil
}

func TestNewFolderFeederSetConfigError(t *testing.T) {
	// The git watcher requires folder.repo_url: SetConfig must fail.
	_, err := NewFolderFeeder(map[string]string{"folder.name": "/", "folder.type": "git", "folder.monitor_type": "repo"})
	if err == nil || !strings.Contains(err.Error(), "folder feeder") {
		t.Fatalf("expected SetConfig error, got %v", err)
	}
}

func TestFolderEventLoopGitRepo(t *testing.T) {
	f, fw, received := xtFolderWithFake(t, "git", map[string]string{"monitor_type": "repo"})
	f.Start()

	fw.events <- cloudwatcher.Event{Key: "commit", Type: cloudwatcher.FileCreated, Object: &cloudwatcher.GitObject{
		Commits: []*cloudwatcher.GitCommit{
			{Hash: "h1", Message: "first", Branch: "main"},
			{Hash: "h2", Message: "second", Branch: "main"},
		},
	}}
	for _, want := range []string{"first", "second"} {
		m := xtFolderRecv(t, received)
		if m.GetMessage() != want {
			t.Errorf("expected commit message %q, got %v", want, m.GetMessage())
		}
		x := m.GetExtra()
		if x["git_event_type"] != "commit" {
			t.Errorf("git_event_type: %v", x["git_event_type"])
		}
		if _, ok := x["git_commits"]; !ok {
			t.Errorf("expected flattened git_commits extra, got %v", x)
		}
	}

	// Errors are only logged: the loop keeps running and handles later events.
	fw.errors <- fmt.Errorf("transient")
	fw.events <- cloudwatcher.Event{Key: "tag", Object: &cloudwatcher.GitObject{Commits: []*cloudwatcher.GitCommit{{Message: "v1.0"}}}}
	if m := xtFolderRecv(t, received); m.GetMessage() != "v1.0" || m.GetExtra()["git_event_type"] != "tag" {
		t.Errorf("tag event: %v %v", m.GetMessage(), m.GetExtra())
	}

	f.Stop()
	select {
	case <-fw.closed:
	default:
		t.Errorf("Stop must close the watcher")
	}
	if f.IsRunning() {
		t.Errorf("feeder should be stopped")
	}
}

func TestFolderEventLoopGitFile(t *testing.T) {
	f, fw, received := xtFolderWithFake(t, "git", map[string]string{"monitor_type": "file"})
	f.Start()
	defer f.Stop()

	fw.events <- cloudwatcher.Event{Key: "src/main.go", Type: cloudwatcher.FileChanged, Object: &cloudwatcher.GitObject{Key: "src/main.go", Hash: "abc", Size: 12}}
	m := xtFolderRecv(t, received)
	x := m.GetExtra()
	if m.GetMessage() != "src/main.go" {
		t.Errorf("main: %v", m.GetMessage())
	}
	if x["op"] != "FileChanged" || x["folder_event"] != "FileChanged" || x["git_event_type"] != "file" || x["folder_service"] != "git" {
		t.Errorf("unexpected extras: %v", x)
	}
	if x["git_hash"] != "abc" || x["git_size"] != "12" {
		t.Errorf("flattened object extras missing: %v", x)
	}
}

func TestFolderEventLoopNonGit(t *testing.T) {
	f, fw, received := xtFolderWithFake(t, "local", nil)
	f.Start()
	defer f.Stop()

	fw.events <- cloudwatcher.Event{Key: "/tmp/a.txt", Type: cloudwatcher.FileDeleted, Object: &cloudwatcher.GitObject{Key: "/tmp/a.txt", Hash: "zz"}}
	m := xtFolderRecv(t, received)
	x := m.GetExtra()
	if m.GetMessage() != "/tmp/a.txt" || x["folder_event"] != "FileDeleted" || x["folder_service"] != "local" || x["hash"] != "zz" {
		t.Errorf("unexpected message: %v %v", m.GetMessage(), x)
	}
	if _, ok := x["git_event_type"]; ok {
		t.Errorf("non-git events must not carry git_event_type")
	}
}
