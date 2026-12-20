package filters

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Matrix86/driplane/data"
)

func TestNewCacheFilter(t *testing.T) {
	filter, err := NewCacheFilter(map[string]string{"none": "none", "target": "main", "ttl": "1s", "file": "/tmp/test_file_cache.dat"})
	if err != nil {
		t.Errorf("constructor returned '%s'", err)
	}
	if e, ok := filter.(*Cache); ok {
		if e.target != "main" {
			t.Errorf("'target' parameter ignored")
		}
	} else {
		t.Errorf("cannot cast to proper Filter...")
	}
}

func TestCacheDoFilterOnMain(t *testing.T) {
	filter, err := NewCacheFilter(map[string]string{"none": "none", "ttl": "1s"})
	if err != nil {
		t.Errorf("constructor returned '%s'", err)
	}
	if e, ok := filter.(*Cache); ok {
		m := data.NewMessageWithExtra("main message", map[string]interface{}{"test": "1"})
		// First time it should return true
		b, err := e.DoFilter(m)
		if b == false {
			t.Errorf("it should return true the first time")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}

		// Second time it should return false
		b, err = e.DoFilter(m)
		if b == true {
			t.Errorf("it should return false the second time")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}

		// waiting 2 secs to check if the value is expired
		time.Sleep(2 * time.Second)

		// value should be expired
		b, err = e.DoFilter(m)
		if b == false {
			t.Errorf("the value should be expired")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}
	} else {
		t.Errorf("cannot cast to proper Filter...")
	}
}

func TestCacheDoFilterOnExtra(t *testing.T) {
	filter, err := NewCacheFilter(map[string]string{"target": "extra", "ttl": "1s"})
	if err != nil {
		t.Errorf("constructor returned '%s'", err)
	}
	if e, ok := filter.(*Cache); ok {
		m := data.NewMessageWithExtra("main message", map[string]interface{}{"extra": "boooo"})
		// First time it should return true
		b, err := e.DoFilter(m)
		if b == false {
			t.Errorf("it should return true the first time")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}

		// Second time it should return false
		b, err = e.DoFilter(m)
		if b == true {
			t.Errorf("it should return false the second time")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}

		// waiting 2 secs to check if the value is expired
		time.Sleep(2 * time.Second)

		// value should be expired
		b, err = e.DoFilter(m)
		if b == false {
			t.Errorf("the value should be expired")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}
	} else {
		t.Errorf("cannot cast to proper Filter...")
	}
}

func TestCacheDoFilterIfExtraNotExist(t *testing.T) {
	filter, err := NewCacheFilter(map[string]string{"target": "unknown"})
	if err != nil {
		t.Errorf("constructor returned '%s'", err)
	}
	if e, ok := filter.(*Cache); ok {
		m := data.NewMessageWithExtra("main message", map[string]interface{}{"test": "1"})
		b, err := e.DoFilter(m)
		if b != true {
			t.Errorf("it should return true")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}
	} else {
		t.Errorf("cannot cast to proper Filter...")
	}
}

func TestCacheDoFilterWithGlobal(t *testing.T) {
	filter1, err := NewCacheFilter(map[string]string{"target": "main", "global": "true"})
	if err != nil {
		t.Errorf("constructor returned '%s'", err)
	}
	filter2, err := NewCacheFilter(map[string]string{"target": "main", "global": "true"})
	if err != nil {
		t.Errorf("constructor returned '%s'", err)
	}
	f1, ok1 := filter1.(*Cache)
	f2, ok2 := filter2.(*Cache)
	if ok1 && ok2 {
		m := data.NewMessageWithExtra("main message", map[string]interface{}{"test": "1"})
		b1, err := f1.DoFilter(m)
		if b1 != true {
			t.Errorf("first time the filter should return TRUE")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}

		b2, err := f2.DoFilter(m)
		if b2 != false {
			t.Errorf("second time the filter should return FALSE")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}
	} else {
		t.Errorf("cannot cast to proper Filter...")
	}
}

func TestCacheDoFilterWithNamed(t *testing.T) {
	filter1, err := NewCacheFilter(map[string]string{"target": "main", "name": "test"})
	if err != nil {
		t.Errorf("constructor returned '%s'", err)
	}
	filter2, err := NewCacheFilter(map[string]string{"target": "main", "name": "test"})
	if err != nil {
		t.Errorf("constructor returned '%s'", err)
	}
	f1, ok1 := filter1.(*Cache)
	f2, ok2 := filter2.(*Cache)
	if ok1 && ok2 {
		m := data.NewMessageWithExtra("main message", map[string]interface{}{"test": "1"})
		b1, err := f1.DoFilter(m)
		if b1 != true {
			t.Errorf("first time the filter should return TRUE")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}

		b2, err := f2.DoFilter(m)
		if b2 != false {
			t.Errorf("second time the filter should return FALSE")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}
	} else {
		t.Errorf("cannot cast to proper Filter...")
	}
}

func TestCacheDoFilterFirstRun(t *testing.T) {
	filter, err := NewCacheFilter(map[string]string{"target": "main"})
	if err != nil {
		t.Errorf("constructor returned '%s'", err)
	}
	if e, ok := filter.(*Cache); ok {
		m := data.NewMessageWithExtra("main message", map[string]interface{}{"test": "1"})
		m.SetFirstRun()
		b, err := e.DoFilter(m)
		if b != false {
			t.Errorf("it should return false")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}

		m.ClearFirstRun()
		b, err = e.DoFilter(m)
		if b != false {
			t.Errorf("it should return false")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}

		m.SetMessage("new message")
		m.ClearFirstRun()
		b, err = e.DoFilter(m)
		if b != true {
			t.Errorf("it should return true")
		}
		if err != nil {
			t.Errorf("DoFilter cannot return an error '%s'", err)
		}
	} else {
		t.Errorf("cannot cast to proper Filter...")
	}
}

func TestNewCacheFilterInvalidDurations(t *testing.T) {
	if _, err := NewCacheFilter(map[string]string{"sync_time": "soon"}); err == nil {
		t.Errorf("expected error for invalid sync_time")
	}
	if _, err := NewCacheFilter(map[string]string{"ttl": "forever"}); err == nil {
		t.Errorf("expected error for invalid ttl")
	}
}

func TestNewCacheFilterOptions(t *testing.T) {
	filter, err := NewCacheFilter(map[string]string{"sync_time": "90s", "refresh_on_get": "false", "ignore_first_run": "true"})
	if err != nil {
		t.Fatalf("constructor returned '%s'", err)
	}
	f := filter.(*Cache)
	defer f.OnEvent(&data.Event{Type: "shutdown"})
	if f.syncTime != 90*time.Second || f.refreshOnGet || !f.ignoreFirstRun {
		t.Fatalf("options not applied: sync=%s refresh=%v ignore=%v", f.syncTime, f.refreshOnGet, f.ignoreFirstRun)
	}

	// ignore_first_run: a first-run message seen for the first time passes.
	m := data.NewMessage("hello")
	m.SetFirstRun()
	if ok, err := f.DoFilter(m); !ok || err != nil {
		t.Fatalf("first-run message with ignore_first_run should pass, got (%v,%v)", ok, err)
	}
	// Seen again: dropped (and, with refresh_on_get=false, not refreshed).
	if ok, _ := f.DoFilter(data.NewMessage("hello")); ok {
		t.Fatalf("cached message should be dropped")
	}
}

func TestNewCacheFilterPersistence(t *testing.T) {
	dir := t.TempDir()
	if _, err := NewCacheFilter(map[string]string{"file": filepath.Join(dir, "missing", "cache.dat")}); err == nil {
		t.Errorf("expected error when the cache file cannot be created")
	}

	file := filepath.Join(dir, "cache.dat")
	filter, err := NewCacheFilter(map[string]string{"file": file})
	if err != nil {
		t.Fatalf("constructor returned '%s'", err)
	}
	f := filter.(*Cache)
	if f.persistentFile != file {
		t.Errorf("persistentFile: %q", f.persistentFile)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("cache file should have been created: %s", err)
	}
	f.OnEvent(&data.Event{Type: "shutdown"})
}

func TestCacheOnEventShutdownClosesCache(t *testing.T) {
	filter, _ := NewCacheFilter(map[string]string{})
	f := filter.(*Cache)
	f.OnEvent(&data.Event{Type: "other"})
	if err := f.cache.SetPersistence(filepath.Join(t.TempDir(), "a.dat")); err != nil {
		t.Fatalf("cache must still be open after a non-shutdown event: %s", err)
	}

	filter, _ = NewCacheFilter(map[string]string{})
	f = filter.(*Cache)
	f.OnEvent(&data.Event{Type: "shutdown"})
	if err := f.cache.SetPersistence(filepath.Join(t.TempDir(), "b.dat")); err == nil {
		t.Fatalf("cache should be closed after shutdown")
	}
	// A second shutdown is harmless.
	f.OnEvent(&data.Event{Type: "shutdown"})
}
