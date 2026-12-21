package filters

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"github.com/Matrix86/driplane/data"
)

func TestNewTelegramFilter(t *testing.T) {
	filter, err := NewTelegramFilter(map[string]string{
		"action":   "send_message",
		"to":       "user123",
		"text":     "Hello {{.main}}",
		"filename": "/tmp/{{.main}}",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f, ok := filter.(*Telegram)
	if !ok {
		t.Fatal("cannot cast to *Telegram")
	}
	if f.action != "send_message" {
		t.Errorf("expected action 'send_message', got '%s'", f.action)
	}
	if f.to == nil {
		t.Errorf("expected 'to' template to be set")
	}
	if f.message == nil {
		t.Errorf("expected 'message' template to be set")
	}
	if f.downloadPath == nil {
		t.Errorf("expected 'downloadPath' template to be set")
	}
}

func TestNewTelegramFilterDefaultAction(t *testing.T) {
	filter, err := NewTelegramFilter(map[string]string{
		"to":   "user123",
		"text": "hello",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*Telegram)
	if f.action != "send_message" {
		t.Errorf("default action should be 'send_message', got '%s'", f.action)
	}
}

func TestNewTelegramFilterWithChatID(t *testing.T) {
	filter, err := NewTelegramFilter(map[string]string{
		"action":    "send_message",
		"to_chatid": "12345",
		"text":      "hello",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*Telegram)
	if f.toChat == nil {
		t.Errorf("expected 'toChat' template to be set")
	}
}

func TestNewTelegramFilterDownloadFile(t *testing.T) {
	filter, err := NewTelegramFilter(map[string]string{
		"action":   "download_file",
		"filename": "/tmp/downloads/{{.main}}",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*Telegram)
	if f.action != "download_file" {
		t.Errorf("expected action 'download_file', got '%s'", f.action)
	}
}

func TestNewTelegramFilterDownloadFileMissingFilename(t *testing.T) {
	_, err := NewTelegramFilter(map[string]string{
		"action": "download_file",
	})
	if err == nil {
		t.Errorf("expected error when download_file action is missing filename")
	}
}

func TestNewTelegramFilterSendMessageMissingText(t *testing.T) {
	_, err := NewTelegramFilter(map[string]string{
		"action": "send_message",
		"to":     "user",
	})
	if err == nil {
		t.Errorf("expected error when send_message action is missing text")
	}
}

func TestNewTelegramFilterSendMessageMissingRecipient(t *testing.T) {
	_, err := NewTelegramFilter(map[string]string{
		"action": "send_message",
		"text":   "hello",
	})
	if err == nil {
		t.Errorf("expected error when send_message has no to or to_chatid")
	}
}

func TestNewTelegramFilterInvalidAction(t *testing.T) {
	_, err := NewTelegramFilter(map[string]string{
		"action": "invalid_action",
	})
	if err == nil {
		t.Errorf("expected error for invalid action")
	}
}

func TestNewTelegramFilterInvalidToTemplate(t *testing.T) {
	_, err := NewTelegramFilter(map[string]string{
		"action": "send_message",
		"to":     "{{.invalid",
		"text":   "hello",
	})
	if err == nil {
		t.Errorf("expected error for invalid 'to' template")
	}
}

func TestNewTelegramFilterInvalidTextTemplate(t *testing.T) {
	_, err := NewTelegramFilter(map[string]string{
		"action": "send_message",
		"to":     "user",
		"text":   "{{.invalid",
	})
	if err == nil {
		t.Errorf("expected error for invalid 'text' template")
	}
}

func TestNewTelegramFilterInvalidChatIDTemplate(t *testing.T) {
	_, err := NewTelegramFilter(map[string]string{
		"action":    "send_message",
		"to_chatid": "{{.invalid",
		"text":      "hello",
	})
	if err == nil {
		t.Errorf("expected error for invalid 'to_chatid' template")
	}
}

func TestNewTelegramFilterInvalidFilenameTemplate(t *testing.T) {
	_, err := NewTelegramFilter(map[string]string{
		"action":   "download_file",
		"filename": "{{.invalid",
	})
	if err == nil {
		t.Errorf("expected error for invalid 'filename' template")
	}
}

func TestTelegramDoFilterNoTelegramAPI(t *testing.T) {
	filter, _ := NewTelegramFilter(map[string]string{
		"action": "send_message",
		"to":     "user",
		"text":   "hello",
	})
	f := filter.(*Telegram)

	// Message without _telegram_api target → should return false
	msg := data.NewMessage("test")
	ok, err := f.DoFilter(msg)
	if err != nil {
		t.Errorf("expected no error when telegram API is missing, got: %s", err)
	}
	if ok {
		t.Errorf("DoFilter should return false without telegram API")
	}
}

func TestTelegramOnEvent(t *testing.T) {
	filter, _ := NewTelegramFilter(map[string]string{
		"action": "send_message",
		"to":     "user",
		"text":   "hello",
	})
	f := filter.(*Telegram)
	f.OnEvent(&data.Event{})
}

func TestTelegramFilterSprigFunctions(t *testing.T) {
	filter, err := NewTelegramFilter(map[string]string{
		"action": "send_message",
		"to":     "{{ .main | lower }}",
		"text":   "{{ .main | upper }}",
	})
	if err != nil {
		t.Fatalf("constructor should accept sprig functions: %s", err)
	}
	f := filter.(*Telegram)
	if f.to == nil {
		t.Error("'to' template should be set")
	}
	if f.message == nil {
		t.Error("'message' template should be set")
	}

	msg := data.NewMessage("Hello")
	toResult, err := msg.ApplyPlaceholder(f.to)
	if err != nil {
		t.Fatalf("ApplyPlaceholder on 'to' returned error: %s", err)
	}
	if toResult != "hello" {
		t.Errorf("expected 'hello', got '%s'", toResult)
	}

	textResult, err := msg.ApplyPlaceholder(f.message)
	if err != nil {
		t.Fatalf("ApplyPlaceholder on 'message' returned error: %s", err)
	}
	if textResult != "HELLO" {
		t.Errorf("expected 'HELLO', got '%s'", textResult)
	}
}

func TestTelegramFilterRegistered(t *testing.T) {
	if _, ok := filterFactories["telegramfilter"]; !ok {
		t.Errorf("telegram filter should be registered as 'telegramfilter'")
	}
}

// tgFakeInvoker is an in-process tg.Invoker: every RPC is answered by the
// handler and the response is round-tripped through the TL codec, like a real
// MTProto response.
type tgFakeInvoker struct {
	mu      sync.Mutex
	calls   []bin.Encoder
	handler func(req bin.Encoder) (bin.Encoder, error)
}

func (f *tgFakeInvoker) Invoke(_ context.Context, input bin.Encoder, output bin.Decoder) error {
	f.mu.Lock()
	f.calls = append(f.calls, input)
	f.mu.Unlock()
	resp, err := f.handler(input)
	if err != nil {
		return err
	}
	var b bin.Buffer
	if err := resp.Encode(&b); err != nil {
		return err
	}
	return output.Decode(&b)
}

func (f *tgFakeInvoker) requests() []bin.Encoder {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]bin.Encoder(nil), f.calls...)
}

func tgNewFilter(t *testing.T, params map[string]string) *Telegram {
	t.Helper()
	filter, err := NewTelegramFilter(params)
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}
	return filter.(*Telegram)
}

func tgMessageWithAPI(main string, inv *tgFakeInvoker) *data.Message {
	msg := data.NewMessage(main)
	msg.SetExtra("_telegram_api", tg.NewClient(inv))
	return msg
}

// tgFileServer answers upload.getFile with content and records the requested
// location.
func tgFileServer(content []byte, loc *tg.InputFileLocationClass) func(req bin.Encoder) (bin.Encoder, error) {
	var mu sync.Mutex
	return func(req bin.Encoder) (bin.Encoder, error) {
		r, ok := req.(*tg.UploadGetFileRequest)
		if !ok {
			return nil, fmt.Errorf("unexpected request %T", req)
		}
		mu.Lock()
		*loc = r.Location
		mu.Unlock()
		var chunk []byte
		if r.Offset < int64(len(content)) {
			end := r.Offset + int64(r.Limit)
			if end > int64(len(content)) {
				end = int64(len(content))
			}
			chunk = content[r.Offset:end]
		}
		return &tg.UploadFile{Type: &tg.StorageFileUnknown{}, Bytes: chunk}, nil
	}
}

func TestTelegramFilterGetDocFilename(t *testing.T) {
	f := tgNewFilter(t, map[string]string{"action": "download_file", "filename": "x"})
	date := 1700000000
	ts := time.Unix(int64(date), 0).Format(dateLayout)

	cases := []struct {
		mime  string
		attrs []tg.DocumentAttributeClass
		want  string
	}{
		{"image/png", []tg.DocumentAttributeClass{&tg.DocumentAttributeImageSize{}}, "doc9_" + ts + ".png"},
		{"image/webp", []tg.DocumentAttributeClass{&tg.DocumentAttributeImageSize{}}, "doc9_" + ts + ".webp"},
		{"image/tiff", []tg.DocumentAttributeClass{&tg.DocumentAttributeImageSize{}}, "doc9_" + ts + ".tif"},
		{"image/x", []tg.DocumentAttributeClass{&tg.DocumentAttributeImageSize{}}, "doc9_" + ts + ".jpg"},
		{"", []tg.DocumentAttributeClass{&tg.DocumentAttributeAnimated{}}, "doc9_" + ts + ".gif"},
		{"", []tg.DocumentAttributeClass{&tg.DocumentAttributeSticker{}}, "doc9_" + ts + ".webp"},
		{"video/mpeg", []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{}}, "doc9_" + ts + ".mpeg"},
		{"video/webm", []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{}}, "doc9_" + ts + ".webm"},
		{"video/ogg", []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{}}, "doc9_" + ts + ".ogg"},
		{"video/x", []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{}}, "doc9_" + ts + ".mp4"},
		{"audio/webm", []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{}}, "doc9_" + ts + ".webm"},
		{"audio/aac", []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{}}, "doc9_" + ts + ".aac"},
		{"audio/ogg", []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{}}, "doc9_" + ts + ".ogg"},
		{"audio/x", []tg.DocumentAttributeClass{&tg.DocumentAttributeAudio{}}, "doc9_" + ts + ".mp3"},
		{"", []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: "song.flac"}, &tg.DocumentAttributeAudio{}}, "song.flac"},
		{"", nil, "doc9_" + ts},
	}
	for _, c := range cases {
		got := f.getDocFilename(&tg.Document{ID: 9, Date: date, MimeType: c.mime, Attributes: c.attrs})
		if got != c.want {
			t.Errorf("mime %q attrs %v: expected %q, got %q", c.mime, c.attrs, c.want, got)
		}
	}
}

func TestTelegramDoFilterSendMessageToUser(t *testing.T) {
	inv := &tgFakeInvoker{handler: func(req bin.Encoder) (bin.Encoder, error) {
		switch r := req.(type) {
		case *tg.ContactsResolveUsernameRequest:
			if r.Username != "alice" {
				return nil, fmt.Errorf("unexpected username %q", r.Username)
			}
			return &tg.ContactsResolvedPeer{
				Peer:  &tg.PeerUser{UserID: 77},
				Users: []tg.UserClass{&tg.User{ID: 77, AccessHash: 99}},
			}, nil
		case *tg.MessagesSendMessageRequest:
			return &tg.Updates{}, nil
		}
		return nil, fmt.Errorf("unexpected request %T", req)
	}}
	f := tgNewFilter(t, map[string]string{"to": "{{ .user }}", "text": "Hi {{ .main }}"})
	msg := tgMessageWithAPI("Bob", inv)
	msg.SetExtra("user", "alice")

	ok, err := f.DoFilter(msg)
	if err != nil || !ok {
		t.Fatalf("expected (true, nil), got (%v, %v)", ok, err)
	}
	reqs := inv.requests()
	send, isSend := reqs[len(reqs)-1].(*tg.MessagesSendMessageRequest)
	if !isSend {
		t.Fatalf("last request should be sendMessage, got %T", reqs[len(reqs)-1])
	}
	if send.Message != "Hi Bob" {
		t.Errorf("unexpected text %q", send.Message)
	}
	p, isUser := send.Peer.(*tg.InputPeerUser)
	if !isUser || p.UserID != 77 || p.AccessHash != 99 {
		t.Errorf("unexpected peer %#v", send.Peer)
	}
}

func TestTelegramDoFilterSendMessageToChat(t *testing.T) {
	inv := &tgFakeInvoker{handler: func(req bin.Encoder) (bin.Encoder, error) {
		if _, ok := req.(*tg.MessagesSendMessageRequest); ok {
			return &tg.Updates{}, nil
		}
		return nil, fmt.Errorf("unexpected request %T", req)
	}}
	f := tgNewFilter(t, map[string]string{"to_chatid": "{{ .chat }}", "text": "{{ .main }}"})
	msg := tgMessageWithAPI("payload", inv)
	msg.SetExtra("chat", "12345")

	ok, err := f.DoFilter(msg)
	if err != nil || !ok {
		t.Fatalf("expected (true, nil), got (%v, %v)", ok, err)
	}
	reqs := inv.requests()
	if len(reqs) != 1 {
		t.Fatalf("expected one request, got %d", len(reqs))
	}
	send := reqs[0].(*tg.MessagesSendMessageRequest)
	if send.Message != "payload" {
		t.Errorf("unexpected text %q", send.Message)
	}
	if p, ok := send.Peer.(*tg.InputPeerChat); !ok || p.ChatID != 12345 {
		t.Errorf("unexpected peer %#v", send.Peer)
	}
}

func TestTelegramDoFilterSendMessageErrors(t *testing.T) {
	failing := func() *tgFakeInvoker {
		return &tgFakeInvoker{handler: func(req bin.Encoder) (bin.Encoder, error) {
			return nil, errors.New("rpc failed")
		}}
	}

	cases := map[string]map[string]string{
		"text template":    {"to": "alice", "text": `{{ fail "bad" }}`},
		"to template":      {"to": `{{ fail "bad" }}`, "text": "x"},
		"to rpc":           {"to": "alice", "text": "x"},
		"chatid template":  {"to_chatid": `{{ fail "bad" }}`, "text": "x"},
		"chatid not a num": {"to_chatid": "abc", "text": "x"},
		"chatid rpc":       {"to_chatid": "1", "text": "x"},
	}
	for name, params := range cases {
		t.Run(name, func(t *testing.T) {
			f := tgNewFilter(t, params)
			ok, err := f.DoFilter(tgMessageWithAPI("m", failing()))
			if err == nil || ok {
				t.Errorf("expected (false, error), got (%v, %v)", ok, err)
			}
		})
	}
}

func TestTelegramDoFilterDownloadNoMedia(t *testing.T) {
	inv := &tgFakeInvoker{handler: func(req bin.Encoder) (bin.Encoder, error) {
		return nil, errors.New("unexpected")
	}}
	f := tgNewFilter(t, map[string]string{"action": "download_file", "filename": "/nonexistent/x"})

	ok, err := f.DoFilter(tgMessageWithAPI("m", inv))
	if err != nil || ok {
		t.Errorf("no media: expected (false, nil), got (%v, %v)", ok, err)
	}

	msg := tgMessageWithAPI("m", inv)
	msg.SetExtra("_msg_media", &tg.MessageMediaGeo{})
	ok, err = f.DoFilter(msg)
	if err != nil || ok {
		t.Errorf("unsupported media: expected (false, nil), got (%v, %v)", ok, err)
	}

	empty := &tg.MessageMediaDocument{}
	empty.SetDocument(&tg.DocumentEmpty{ID: 1})
	msg.SetExtra("_msg_media", empty)
	ok, err = f.DoFilter(msg)
	if err != nil || ok {
		t.Errorf("empty document: expected (false, nil), got (%v, %v)", ok, err)
	}

	emptyPhoto := &tg.MessageMediaPhoto{}
	emptyPhoto.SetPhoto(&tg.PhotoEmpty{ID: 1})
	msg.SetExtra("_msg_media", emptyPhoto)
	ok, err = f.DoFilter(msg)
	if err != nil || ok {
		t.Errorf("empty photo: expected (false, nil), got (%v, %v)", ok, err)
	}
	if n := len(inv.requests()); n != 0 {
		t.Errorf("no RPC expected, got %d", n)
	}
}

func TestTelegramDoFilterDownloadDocument(t *testing.T) {
	content := []byte("document content")
	var loc tg.InputFileLocationClass
	inv := &tgFakeInvoker{handler: tgFileServer(content, &loc)}

	dir := t.TempDir()
	f := tgNewFilter(t, map[string]string{
		"action":   "download_file",
		"filename": dir + "/sub/{{ .msg_filename }}",
	})

	media := &tg.MessageMediaDocument{}
	media.SetDocument(&tg.Document{
		ID: 5, AccessHash: 6, FileReference: []byte{1},
		Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: "doc.txt"}},
	})
	msg := tgMessageWithAPI("m", inv)
	msg.SetExtra("_msg_media", media)

	ok, err := f.DoFilter(msg)
	if err != nil || !ok {
		t.Fatalf("expected (true, nil), got (%v, %v)", ok, err)
	}
	if got := msg.GetExtra()["msg_filename"]; got != "doc.txt" {
		t.Errorf("msg_filename: expected doc.txt, got %v", got)
	}
	b, err := os.ReadFile(filepath.Join(dir, "sub", "doc.txt"))
	if err != nil {
		t.Fatalf("downloaded file missing: %s", err)
	}
	if string(b) != string(content) {
		t.Errorf("unexpected content %q", b)
	}
	l, isDoc := loc.(*tg.InputDocumentFileLocation)
	if !isDoc || l.ID != 5 || l.AccessHash != 6 {
		t.Errorf("unexpected location %#v", loc)
	}
}

func TestTelegramDoFilterDownloadDocumentFailures(t *testing.T) {
	media := &tg.MessageMediaDocument{}
	media.SetDocument(&tg.Document{ID: 5})

	// RPC error: the download fails and propagation stops without error.
	inv := &tgFakeInvoker{handler: func(req bin.Encoder) (bin.Encoder, error) {
		return nil, errors.New("rpc failed")
	}}
	f := tgNewFilter(t, map[string]string{"action": "download_file", "filename": t.TempDir() + "/{{ .msg_filename }}"})
	msg := tgMessageWithAPI("m", inv)
	msg.SetExtra("_msg_media", media)
	ok, err := f.DoFilter(msg)
	if err != nil || ok {
		t.Errorf("expected (false, nil), got (%v, %v)", ok, err)
	}

	// Template error is returned.
	f = tgNewFilter(t, map[string]string{"action": "download_file", "filename": `{{ fail "bad" }}`})
	ok, err = f.DoFilter(msg)
	if err == nil || ok {
		t.Errorf("expected (false, error), got (%v, %v)", ok, err)
	}
}

func TestTelegramDoFilterDownloadPhoto(t *testing.T) {
	content := []byte("jpeg bytes")
	var loc tg.InputFileLocationClass
	inv := &tgFakeInvoker{handler: tgFileServer(content, &loc)}

	dir := t.TempDir()
	f := tgNewFilter(t, map[string]string{
		"action":   "download_file",
		"filename": dir + "/{{ .msg_filename }}",
	})

	date := 1700000000
	media := &tg.MessageMediaPhoto{}
	media.SetPhoto(&tg.Photo{
		ID: 8, AccessHash: 9, FileReference: []byte{2}, Date: date,
		Sizes: []tg.PhotoSizeClass{
			&tg.PhotoSize{Type: "s", W: 90, H: 90},
			&tg.PhotoSize{Type: "y", W: 1280, H: 960},
			&tg.PhotoSizeEmpty{Type: "z"},
			&tg.PhotoSize{Type: "m", W: 320, H: 240},
		},
	})
	msg := tgMessageWithAPI("m", inv)
	msg.SetExtra("_msg_media", media)

	ok, err := f.DoFilter(msg)
	if err != nil || !ok {
		t.Fatalf("expected (true, nil), got (%v, %v)", ok, err)
	}
	want := fmt.Sprintf("photo8_%s.jpg", time.Unix(int64(date), 0).Format(dateLayout))
	if got := msg.GetExtra()["msg_filename"]; got != want {
		t.Errorf("msg_filename: expected %s, got %v", want, got)
	}
	b, err := os.ReadFile(filepath.Join(dir, want))
	if err != nil || string(b) != string(content) {
		t.Errorf("downloaded photo: %q, %v", b, err)
	}
	l, isPhoto := loc.(*tg.InputPhotoFileLocation)
	if !isPhoto || l.ID != 8 || l.AccessHash != 9 || l.ThumbSize != "y" {
		t.Errorf("expected biggest size 'y' to be requested, got %#v", loc)
	}
}

func TestTelegramDoFilterDownloadPhotoFailures(t *testing.T) {
	media := &tg.MessageMediaPhoto{}
	media.SetPhoto(&tg.Photo{ID: 8, Sizes: []tg.PhotoSizeClass{&tg.PhotoSize{Type: "y", W: 1, H: 1}}})

	inv := &tgFakeInvoker{handler: func(req bin.Encoder) (bin.Encoder, error) {
		return nil, errors.New("rpc failed")
	}}
	f := tgNewFilter(t, map[string]string{"action": "download_file", "filename": t.TempDir() + "/{{ .msg_filename }}"})
	msg := tgMessageWithAPI("m", inv)
	msg.SetExtra("_msg_media", media)
	ok, err := f.DoFilter(msg)
	if err != nil || ok {
		t.Errorf("expected (false, nil), got (%v, %v)", ok, err)
	}

	f = tgNewFilter(t, map[string]string{"action": "download_file", "filename": `{{ fail "bad" }}`})
	ok, err = f.DoFilter(msg)
	if err == nil || ok {
		t.Errorf("expected (false, error), got (%v, %v)", ok, err)
	}
}
