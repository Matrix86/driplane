package filters

import (
	"bufio"
	"encoding/base64"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Matrix86/driplane/data"
)

func TestNewMailFilter(t *testing.T) {
	filter, err := NewMailFilter(map[string]string{
		"body":     "<b>{{.main}}</b>",
		"username": "user@example.com",
		"password": "secret",
		"host":     "smtp.example.com",
		"port":     "587",
		"fromAddr": "sender@example.com",
		"fromName": "Sender",
		"to":       "a@b.com,c@d.com",
		"subject":  "Test Subject",
		"use_auth": "true",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f, ok := filter.(*Mail)
	if !ok {
		t.Fatal("cannot cast to *Mail")
	}
	if f.username != "user@example.com" {
		t.Errorf("expected username 'user@example.com', got '%s'", f.username)
	}
	if f.password != "secret" {
		t.Errorf("expected password 'secret', got '%s'", f.password)
	}
	if f.server != "smtp.example.com" {
		t.Errorf("expected server 'smtp.example.com', got '%s'", f.server)
	}
	if f.port != 587 {
		t.Errorf("expected port 587, got %d", f.port)
	}
	if f.fromAddr != "sender@example.com" {
		t.Errorf("expected fromAddr 'sender@example.com', got '%s'", f.fromAddr)
	}
	if f.fromName != "Sender" {
		t.Errorf("expected fromName 'Sender', got '%s'", f.fromName)
	}
	if len(f.to) != 2 {
		t.Errorf("expected 2 recipients, got %d", len(f.to))
	}
	if f.subject != "Test Subject" {
		t.Errorf("expected subject 'Test Subject', got '%s'", f.subject)
	}
	if !f.useAuth {
		t.Errorf("expected useAuth to be true")
	}
	if f.template == nil {
		t.Errorf("expected template to be set")
	}
}

func TestNewMailFilterDefaults(t *testing.T) {
	filter, err := NewMailFilter(map[string]string{})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*Mail)
	if f.useAuth {
		t.Errorf("default useAuth should be false")
	}
	if f.template != nil {
		t.Errorf("default template should be nil")
	}
}

func TestNewMailFilterInvalidPort(t *testing.T) {
	_, err := NewMailFilter(map[string]string{
		"port": "notanumber",
	})
	if err == nil {
		t.Errorf("expected error for invalid port")
	}
}

func TestNewMailFilterInvalidBodyTemplate(t *testing.T) {
	_, err := NewMailFilter(map[string]string{
		"body": "{{.invalid",
	})
	if err == nil {
		t.Errorf("expected error for invalid body template")
	}
}

func TestMailDoFilterNonStringMessage(t *testing.T) {
	filter, _ := NewMailFilter(map[string]string{
		"host": "localhost",
		"port": "25",
	})
	f := filter.(*Mail)

	msg := data.NewMessage(12345)
	ok, err := f.DoFilter(msg)
	if err == nil {
		t.Errorf("expected error for non-string message")
	}
	if ok {
		t.Errorf("DoFilter should return false for non-string message")
	}
}

func TestMailDoFilterConnectionFailure(t *testing.T) {
	filter, _ := NewMailFilter(map[string]string{
		"host": "127.0.0.1",
		"port": "1",
		"to":   "test@example.com",
	})
	f := filter.(*Mail)

	msg := data.NewMessage("test message")
	_, err := f.DoFilter(msg)
	// Should fail to connect to SMTP on port 1
	if err == nil {
		t.Errorf("expected error when SMTP is not reachable")
	}
}

func TestMailOnEvent(t *testing.T) {
	filter, _ := NewMailFilter(map[string]string{})
	f := filter.(*Mail)
	f.OnEvent(&data.Event{})
}

func TestNewMailFilterSprigFunctions(t *testing.T) {
	filter, err := NewMailFilter(map[string]string{
		"body": "{{ .main | upper }}",
	})
	if err != nil {
		t.Fatalf("constructor should accept sprig functions: %s", err)
	}
	f := filter.(*Mail)
	if f.template == nil {
		t.Fatal("template should be set")
	}

	msg := data.NewMessage("hello")
	result, err := msg.ApplyPlaceholder(f.template)
	if err != nil {
		t.Fatalf("ApplyPlaceholder returned error: %s", err)
	}
	if result != "HELLO" {
		t.Errorf("expected 'HELLO', got '%s'", result)
	}
}

func TestMailFilterRegistered(t *testing.T) {
	if _, ok := filterFactories["mailfilter"]; !ok {
		t.Errorf("mail filter should be registered as 'mailfilter'")
	}
}

// xtSMTPServer is a minimal in-process SMTP server for tests.
type xtSMTPServer struct {
	ln        net.Listener
	advertise string // extra EHLO capability, e.g. "AUTH PLAIN"

	mu       sync.Mutex
	conns    []net.Conn
	auth     []string // decoded AUTH PLAIN payloads
	rcpts    []string
	messages []string
}

func xtNewSMTPServer(t *testing.T, advertise string) *xtSMTPServer {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &xtSMTPServer{ln: ln, advertise: advertise}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns = append(s.conns, c)
			s.mu.Unlock()
			go s.serve(c)
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		s.mu.Lock()
		for _, c := range s.conns {
			c.Close()
		}
		s.mu.Unlock()
	})
	return s
}

func (s *xtSMTPServer) port() string {
	return strconv.Itoa(s.ln.Addr().(*net.TCPAddr).Port)
}

func (s *xtSMTPServer) serve(c net.Conn) {
	r := bufio.NewReader(c)
	write := func(line string) { io.WriteString(c, line+"\r\n") }
	write("220 xt ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			if s.advertise != "" {
				write("250-xt")
				write("250 " + s.advertise)
			} else {
				write("250 xt")
			}
		case strings.HasPrefix(cmd, "HELO"):
			write("250 xt")
		case strings.HasPrefix(cmd, "AUTH PLAIN "):
			dec, _ := base64.StdEncoding.DecodeString(line[len("AUTH PLAIN "):])
			s.mu.Lock()
			s.auth = append(s.auth, string(dec))
			s.mu.Unlock()
			write("235 ok")
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			write("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			if strings.Contains(line, "reject") {
				write("550 no such user")
				continue
			}
			s.mu.Lock()
			s.rcpts = append(s.rcpts, line[len("RCPT TO:"):])
			s.mu.Unlock()
			write("250 ok")
		case cmd == "DATA":
			write("354 go ahead")
			var body strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				body.WriteString(l)
			}
			s.mu.Lock()
			s.messages = append(s.messages, body.String())
			s.mu.Unlock()
			write("250 queued")
		case cmd == "RSET" || cmd == "NOOP":
			write("250 ok")
		case cmd == "QUIT":
			write("221 bye")
			c.Close()
			return
		default:
			write("502 unknown")
		}
	}
}

func TestMailDoFilterSendsToEachRecipient(t *testing.T) {
	srv := xtNewSMTPServer(t, "")
	filter, err := NewMailFilter(map[string]string{
		"host":     "127.0.0.1",
		"port":     srv.port(),
		"fromAddr": "bot@example.com",
		"fromName": "Driplane Bot",
		"to":       "a@example.com,b@example.com",
		"subject":  "Alert",
		"body":     "<b>{{ .main }}</b> from {{ .src }}",
	})
	if err != nil {
		t.Fatal(err)
	}
	msg := data.NewMessageWithExtra("disk full", map[string]interface{}{"src": "host1"})
	ok, err := filter.(*Mail).DoFilter(msg)
	if !ok || err != nil {
		t.Fatalf("DoFilter: %v %v", ok, err)
	}

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(srv.messages))
	}
	if len(srv.auth) != 0 {
		t.Errorf("no AUTH expected without use_auth, got %v", srv.auth)
	}
	for i, to := range []string{"a@example.com", "b@example.com"} {
		m := srv.messages[i]
		if !strings.Contains(srv.rcpts[i], to) {
			t.Errorf("rcpt %d: %s", i, srv.rcpts[i])
		}
		for _, want := range []string{"To: " + to, "Subject: Alert", `From: "Driplane Bot" <bot@example.com>`, "<b>disk full</b> from host1", "text/html"} {
			if !strings.Contains(m, want) {
				t.Errorf("message %d missing %q:\n%s", i, want, m)
			}
		}
	}
}

func TestMailDoFilterWithAuthAndBytes(t *testing.T) {
	srv := xtNewSMTPServer(t, "AUTH PLAIN")
	filter, _ := NewMailFilter(map[string]string{
		"host":     "127.0.0.1",
		"port":     srv.port(),
		"username": "user",
		"password": "pass",
		"use_auth": "true",
		"fromAddr": "bot@example.com",
		"to":       "ok@example.com,reject@example.com",
		"subject":  "S",
	})
	// []byte main is accepted; a rejected recipient is only logged.
	ok, err := filter.(*Mail).DoFilter(data.NewMessage([]byte("raw body")))
	if !ok || err != nil {
		t.Fatalf("DoFilter: %v %v", ok, err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.auth) != 1 || srv.auth[0] != "\x00user\x00pass" {
		t.Fatalf("AUTH PLAIN payload: %q", srv.auth)
	}
	if len(srv.messages) != 1 || !strings.Contains(srv.messages[0], "To: ok@example.com") || !strings.Contains(srv.messages[0], "raw body") {
		t.Fatalf("expected only the accepted recipient to get the mail: %q", srv.messages)
	}
}

func TestMailDoFilterBodyRenderError(t *testing.T) {
	srv := xtNewSMTPServer(t, "")
	filter, _ := NewMailFilter(map[string]string{
		"host": "127.0.0.1",
		"port": srv.port(),
		"to":   "a@example.com",
		"body": `{{ fail "boom" }}`,
	})
	ok, err := filter.(*Mail).DoFilter(data.NewMessage("x"))
	if ok || err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected render error, got (%v,%v)", ok, err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.messages) != 0 {
		t.Fatalf("no mail must be sent on render error")
	}
}
