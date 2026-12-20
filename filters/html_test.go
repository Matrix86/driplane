package filters

import (
	"github.com/Matrix86/driplane/data"
	"github.com/asaskevich/EventBus"
	"testing"
)

const htmlTest = `
<!DOCTYPE html>
<html>
  <head>
    <title>Tests for siblings</title>
  </head>
  <BODY>
    <div id="main">
      <div id="n1" class="one even row"></div>
      <div id="n2" class="two odd row"></div>
      <div id="n3" class="three even row"></div>
      <div id="n4" class="four odd row"></div>
      <div id="n5" class="five even row"></div>
      <div id="n6" class="six odd row"></div>
    </div>
    <div id="foot">
      <div id="nf1" class="one even row"></div>
      <div id="nf2" class="two odd row"></div>
      <div id="nf3" class="three even row"></div>
      <div id="nf4" class="four odd row"></div>
      <div id="nf5" class="five even row odder"></div>
      <div id="nf6" class="six odd row"></div>
    </div>
  </BODY>
</html>`

func TestNewHTMLFilter(t *testing.T) {
	filter, err := NewHTMLFilter(map[string]string{"none": "none", "selector": "#selector"})
	if err != nil {
		t.Errorf("constructor returned '%s'", err)
	}
	if e, ok := filter.(*HTML); ok {
		if e.target != "main" {
			t.Errorf("target should be 'main' if not specified")
		}
		if e.attr != "" {
			t.Errorf("attr should be '' if not specified")
		}
		if e.getType != "html" {
			t.Errorf("get should be 'html' if not specified")
		}
		if e.selectors != "#selector" {
			t.Errorf("selector should be '#selector'")
		}
	} else {
		t.Errorf("cannot cast to proper Filter...")
	}
}

func TestNewHTMLFilterParams(t *testing.T) {
	filter, err := NewHTMLFilter(map[string]string{
		"selector": "#selector",
		"target":   "othertarget",
		"get":      "text",
		"attr":     "attr",
	})
	if err != nil {
		t.Errorf("constructor returned '%s'", err)
	}
	if e, ok := filter.(*HTML); ok {
		if e.target != "othertarget" {
			t.Errorf("target should be 'othertarget'")
		}
		if e.attr != "attr" {
			t.Errorf("attr should be 'attr'")
		}
		if e.getType != "text" {
			t.Errorf("get should be 'text'. Received %s", e.getType)
		}
		if e.selectors != "#selector" {
			t.Errorf("selector should be '#selector'")
		}
	} else {
		t.Errorf("cannot cast to proper Filter...")
	}
}

func TestNewHTMLFilterWrongGet(t *testing.T) {
	_, err := NewHTMLFilter(map[string]string{
		"selector": "#selector",
		"get":      "fake",
	})
	if err == nil {
		t.Errorf("constructor should return an error")
	}
	if err.Error() != "get param is not valid" {
		t.Errorf("constructor should return 'constructor should return an error'")
	}
}

func TestHTML_DoFilter(t *testing.T) {
	filter, err := NewHTMLFilter(map[string]string{
		"selector": ".row",
		"target":   "main",
		"get":      "attr",
		"attr":     "id",
	})
	if err != nil {
		t.Errorf("constructor returned '%s'", err)
	}
	if e, ok := filter.(*HTML); ok {
		fb := NewFakeBus()
		filter.setBus(EventBus.Bus(fb))

		msg := htmlTest
		m := data.NewMessage(msg)
		_, err := e.DoFilter(m)
		if err != nil {
			t.Errorf("DoFilter returned an error '%s'", err)
		}
		if m.GetMessage() != msg {
			t.Errorf("the message has been altered by the filter")
		}
		if len(fb.Collected) == 0 || fb.Collected[0].GetMessage() != "n1" {
			t.Errorf("tags have not been extracted correctly")
		}
	} else {
		t.Errorf("cannot cast to proper Filter...")
	}
}

const xtHTMLDoc = `<html><body><ul><li class="it">one <b>1</b></li><li class="it"></li><li class="it">two</li></ul></body></html>`

func TestHTML_DoFilterTextFromBytesExtra(t *testing.T) {
	filter, err := NewHTMLFilter(map[string]string{"selector": "li.it", "get": "text", "target": "body"})
	if err != nil {
		t.Fatalf("constructor returned '%s'", err)
	}
	fb := NewFakeBus()
	filter.setBus(EventBus.Bus(fb))

	m := data.NewMessageWithExtra("main", map[string]interface{}{"body": []byte(xtHTMLDoc)})
	ok, err := filter.(*HTML).DoFilter(m)
	if ok || err != nil {
		t.Fatalf("DoFilter should return (false,nil), got (%v,%v)", ok, err)
	}
	// The empty <li> produces no message.
	if len(fb.Collected) != 2 {
		t.Fatalf("expected 2 propagated messages, got %d", len(fb.Collected))
	}
	if fb.Collected[0].GetMessage() != "one 1" || fb.Collected[1].GetMessage() != "two" {
		t.Errorf("unexpected texts: %v / %v", fb.Collected[0].GetMessage(), fb.Collected[1].GetMessage())
	}
	if fb.Collected[0].GetExtra()["fulltext"] != xtHTMLDoc {
		t.Errorf("fulltext should hold the source document")
	}
	if m.GetMessage() != "main" {
		t.Errorf("original message altered")
	}
}

func TestHTML_DoFilterInnerHTML(t *testing.T) {
	filter, _ := NewHTMLFilter(map[string]string{"selector": "li.it"})
	fb := NewFakeBus()
	filter.setBus(EventBus.Bus(fb))
	if _, err := filter.(*HTML).DoFilter(data.NewMessage(xtHTMLDoc)); err != nil {
		t.Fatalf("DoFilter returned '%s'", err)
	}
	if len(fb.Collected) != 2 || fb.Collected[0].GetMessage() != "one <b>1</b>" {
		t.Fatalf("unexpected inner HTML: %d %v", len(fb.Collected), fb.Collected)
	}
}

func TestHTML_DoFilterUnsupportedType(t *testing.T) {
	filter, _ := NewHTMLFilter(map[string]string{"selector": "li"})
	ok, err := filter.(*HTML).DoFilter(data.NewMessage(42))
	if ok || err == nil {
		t.Fatalf("expected error for non-string data, got (%v,%v)", ok, err)
	}
	filter.(*HTML).OnEvent(&data.Event{})
}
