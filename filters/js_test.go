package filters

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Matrix86/driplane/data"
	"github.com/asaskevich/EventBus"
)

func TestNewJsFilterMissingPath(t *testing.T) {
	_, err := NewJsFilter(map[string]string{})
	// Without path and without rules_path/js_path, it should error
	if err == nil {
		t.Errorf("expected error when path is missing")
	}
}

func TestNewJsFilterMissingFunction(t *testing.T) {
	// Create a temp JS file with a DoFilter function
	tmpDir, err := os.MkdirTemp("", "jsfilter_test_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	jsContent := `function DoFilter(text, extra, params) { return { "filtered": true, "data": text }; }`
	jsFile := filepath.Join(tmpDir, "test.js")
	os.WriteFile(jsFile, []byte(jsContent), 0644)

	filter, err := NewJsFilter(map[string]string{
		"path": jsFile,
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f, ok := filter.(*Js)
	if !ok {
		t.Fatal("cannot cast to *Js")
	}
	// default function should be DoFilter
	if f.function != "DoFilter" {
		t.Errorf("default function should be 'DoFilter', got '%s'", f.function)
	}
}

func TestNewJsFilterCustomFunction(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "jsfilter_custom_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	jsContent := `function CustomFilter(text, extra, params) { return { "filtered": true, "data": text }; }`
	jsFile := filepath.Join(tmpDir, "custom.js")
	os.WriteFile(jsFile, []byte(jsContent), 0644)

	filter, err := NewJsFilter(map[string]string{
		"path":     jsFile,
		"function": "CustomFilter",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*Js)
	if f.function != "CustomFilter" {
		t.Errorf("expected function 'CustomFilter', got '%s'", f.function)
	}
}

func TestNewJsFilterMissingFunctionInFile(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "jsfilter_nofunc_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	jsContent := `function SomeOtherFunction() { return true; }`
	jsFile := filepath.Join(tmpDir, "nofunc.js")
	os.WriteFile(jsFile, []byte(jsContent), 0644)

	_, err = NewJsFilter(map[string]string{
		"path": jsFile,
	})
	if err == nil {
		t.Errorf("expected error when DoFilter function is missing from JS file")
	}
}

func TestNewJsFilterInvalidFile(t *testing.T) {
	_, err := NewJsFilter(map[string]string{
		"path": "/tmp/nonexistent_js_file_99999.js",
	})
	if err == nil {
		t.Errorf("expected error for nonexistent JS file")
	}
}

func TestNewJsFilterRelativePathWithJsPath(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "jsfilter_relpath_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	jsContent := `function DoFilter(text, extra, params) { return { "filtered": true, "data": text }; }`
	jsFile := filepath.Join(tmpDir, "relative.js")
	os.WriteFile(jsFile, []byte(jsContent), 0644)

	filter, err := NewJsFilter(map[string]string{
		"path":            "relative.js",
		"general.js_path": tmpDir,
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*Js)
	if f.filepath != jsFile {
		t.Errorf("expected filepath '%s', got '%s'", jsFile, f.filepath)
	}
}

func TestNewJsFilterRelativePathWithRulesPath(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "jsfilter_rulespath_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	jsContent := `function DoFilter(text, extra, params) { return { "filtered": true, "data": text }; }`
	jsFile := filepath.Join(tmpDir, "fromrules.js")
	os.WriteFile(jsFile, []byte(jsContent), 0644)

	filter, err := NewJsFilter(map[string]string{
		"path":               "fromrules.js",
		"general.rules_path": tmpDir,
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*Js)
	expected := filepath.Join(tmpDir, "fromrules.js")
	if f.filepath != expected {
		t.Errorf("expected filepath '%s', got '%s'", expected, f.filepath)
	}
}

func TestJsDoFilterSimple(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "jsfilter_dofilter_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	jsContent := `function DoFilter(text, extra, params) {
		return { "filtered": true, "data": "processed: " + text };
	}`
	jsFile := filepath.Join(tmpDir, "dofilter.js")
	os.WriteFile(jsFile, []byte(jsContent), 0644)

	filter, err := NewJsFilter(map[string]string{
		"path": jsFile,
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*Js)
	msg := data.NewMessage("hello")
	ok, err := f.DoFilter(msg)
	if err != nil {
		t.Fatalf("DoFilter returned error: %s", err)
	}
	if !ok {
		t.Errorf("DoFilter should return true when filtered=true")
	}
	if msg.GetMessage() != "processed: hello" {
		t.Errorf("expected 'processed: hello', got '%v'", msg.GetMessage())
	}
}

func TestJsDoFilterReturnsFalse(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "jsfilter_false_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	jsContent := `function DoFilter(text, extra, params) {
		return { "filtered": false, "data": text };
	}`
	jsFile := filepath.Join(tmpDir, "filterfalse.js")
	os.WriteFile(jsFile, []byte(jsContent), 0644)

	filter, err := NewJsFilter(map[string]string{
		"path": jsFile,
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*Js)
	msg := data.NewMessage("hello")
	ok, err := f.DoFilter(msg)
	if err != nil {
		t.Fatalf("DoFilter returned error: %s", err)
	}
	if ok {
		t.Errorf("DoFilter should return false when filtered=false")
	}
}

func TestJsDoFilterWithMapData(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "jsfilter_map_*")
	if err != nil {
		t.Fatalf("cannot create temp dir: %s", err)
	}
	defer os.RemoveAll(tmpDir)

	jsContent := `function DoFilter(text, extra, params) {
		return { "filtered": true, "data": {"main": "new_main", "custom_key": "custom_val"} };
	}`
	jsFile := filepath.Join(tmpDir, "mapdata.js")
	os.WriteFile(jsFile, []byte(jsContent), 0644)

	filter, err := NewJsFilter(map[string]string{
		"path": jsFile,
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*Js)
	msg := data.NewMessage("original")
	ok, err := f.DoFilter(msg)
	if err != nil {
		t.Fatalf("DoFilter returned error: %s", err)
	}
	if !ok {
		t.Errorf("DoFilter should return true")
	}
	if msg.GetMessage() != "new_main" {
		t.Errorf("expected main 'new_main', got '%v'", msg.GetMessage())
	}
	extra := msg.GetExtra()
	if v, ok := extra["custom_key"]; !ok || v != "custom_val" {
		t.Errorf("expected custom_key 'custom_val', got '%v'", v)
	}
}

func TestJsOnEvent(t *testing.T) {
	tmpDir, _ := os.MkdirTemp("", "jsfilter_event_*")
	defer os.RemoveAll(tmpDir)

	jsContent := `function DoFilter(text, extra, params) { return { "filtered": true, "data": text }; }`
	jsFile := filepath.Join(tmpDir, "event.js")
	os.WriteFile(jsFile, []byte(jsContent), 0644)

	filter, _ := NewJsFilter(map[string]string{"path": jsFile})
	f := filter.(*Js)
	f.OnEvent(&data.Event{})
}

func TestJsFilterRegistered(t *testing.T) {
	if _, ok := filterFactories["jsfilter"]; !ok {
		t.Errorf("js filter should be registered as 'jsfilter'")
	}
}

func xtNewJs(t *testing.T, src string) *Js {
	t.Helper()
	jsFile := filepath.Join(t.TempDir(), "f.js")
	if err := os.WriteFile(jsFile, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	filter, err := NewJsFilter(map[string]string{"path": jsFile})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}
	return filter.(*Js)
}

func TestJsDoFilterThrows(t *testing.T) {
	f := xtNewJs(t, `function DoFilter(text, extra, params) { throw new Error("kaboom"); }`)
	ok, err := f.DoFilter(data.NewMessage("x"))
	if ok || err == nil || !strings.Contains(err.Error(), "kaboom") {
		t.Fatalf("expected JS error, got (%v,%v)", ok, err)
	}
}

func TestJsDoFilterFilteredAsString(t *testing.T) {
	f := xtNewJs(t, `function DoFilter(text, extra, params) {
		if (text == "yes") { return {"filtered": "true", "data": "upper:" + text.toUpperCase()}; }
		return {"filtered": "nope"};
	}`)
	msg := data.NewMessage("yes")
	ok, err := f.DoFilter(msg)
	if !ok || err != nil {
		t.Fatalf("DoFilter: %v %v", ok, err)
	}
	if msg.GetMessage() != "upper:YES" || msg.GetExtra()["fulltext"] != "yes" {
		t.Fatalf("unexpected message: %v %v", msg.GetMessage(), msg.GetExtra())
	}
	if ok, _ := f.DoFilter(data.NewMessage("no")); ok {
		t.Fatalf(`"filtered":"nope" must not trigger`)
	}
}

func TestJsDoFilterArrayDataPropagatesClones(t *testing.T) {
	f := xtNewJs(t, `function DoFilter(text, extra, params) {
		return {"filtered": true, "data": [{"main": "a", "k": "1"}, {"main": "b", "k": "2"}]};
	}`)
	fb := NewFakeBus()
	f.setBus(EventBus.Bus(fb))

	msg := data.NewMessage("orig")
	ok, err := f.DoFilter(msg)
	if err != nil {
		t.Fatalf("DoFilter returned error: %s", err)
	}
	if ok {
		t.Errorf("original message must not be forwarded when data is an array")
	}
	if msg.GetMessage() != "orig" {
		t.Errorf("original message altered: %v", msg.GetMessage())
	}
	if len(fb.Collected) != 2 {
		t.Fatalf("expected 2 propagated clones, got %d", len(fb.Collected))
	}
	for i, want := range []string{"a", "b"} {
		c := fb.Collected[i]
		if c.GetMessage() != want || c.GetExtra()["k"] != fmt.Sprint(i+1) || c.GetExtra()["fulltext"] != "orig" {
			t.Errorf("clone %d: %v %v", i, c.GetMessage(), c.GetExtra())
		}
	}
}
