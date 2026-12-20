package feeders

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Matrix86/driplane/data"
	"github.com/asaskevich/EventBus"
	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/backend"
	"github.com/emersion/go-imap/backend/memory"
	"github.com/emersion/go-imap/server"
)

// The memory backend of go-imap is not thread safe: every connection is served
// by its own goroutine, so the mailboxes are wrapped with a lock.

type impBackend struct {
	mu          sync.Mutex
	be          *memory.Backend
	uidValidity uint32 // 0 means "use the backend value"
	hideUidNext bool
}

func (b *impBackend) Login(info *imap.ConnInfo, username, password string) (backend.User, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	u, err := b.be.Login(info, username, password)
	if err != nil {
		return nil, err
	}
	return &impUser{User: u, b: b}, nil
}

// addMessage appends an email to the INBOX of the default user
func (b *impBackend) addMessage(t *testing.T, body string) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	u, err := b.be.Login(nil, "username", "password")
	if err != nil {
		t.Fatalf("login: %s", err)
	}
	mbox, err := u.GetMailbox("INBOX")
	if err != nil {
		t.Fatalf("mailbox: %s", err)
	}
	if err := mbox.CreateMessage(nil, time.Now(), strings.NewReader(body)); err != nil {
		t.Fatalf("create message: %s", err)
	}
}

func (b *impBackend) set(f func(b *impBackend)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	f(b)
}

type impUser struct {
	backend.User
	b *impBackend
}

func (u *impUser) GetMailbox(name string) (backend.Mailbox, error) {
	u.b.mu.Lock()
	defer u.b.mu.Unlock()
	m, err := u.User.GetMailbox(name)
	if err != nil {
		return nil, err
	}
	return &impMailbox{Mailbox: m, b: u.b}, nil
}

type impMailbox struct {
	backend.Mailbox
	b *impBackend
}

func (m *impMailbox) Status(items []imap.StatusItem) (*imap.MailboxStatus, error) {
	m.b.mu.Lock()
	defer m.b.mu.Unlock()
	st, err := m.Mailbox.Status(items)
	if err != nil {
		return nil, err
	}
	if m.b.uidValidity != 0 {
		st.UidValidity = m.b.uidValidity
	}
	if m.b.hideUidNext {
		delete(st.Items, imap.StatusUidNext)
		st.UidNext = 0
	}
	return st, nil
}

func (m *impMailbox) ListMessages(uid bool, seqSet *imap.SeqSet, items []imap.FetchItem, ch chan<- *imap.Message) error {
	m.b.mu.Lock()
	defer m.b.mu.Unlock()
	return m.Mailbox.ListMessages(uid, seqSet, items, ch)
}

const impMultipartBody = "From: Alice <alice@example.org>\r\n" +
	"To: Bob <bob@example.org>\r\n" +
	"Cc: carol@example.org\r\n" +
	"Subject: With attachment\r\n" +
	"Date: Thu, 12 May 2016 10:00:00 +0200\r\n" +
	"Message-ID: <attach@localhost>\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: multipart/mixed; boundary=XYZ\r\n" +
	"\r\n" +
	"--XYZ\r\n" +
	"Content-Type: text/plain\r\n" +
	"\r\n" +
	"the text part\r\n" +
	"--XYZ\r\n" +
	"Content-Type: application/octet-stream\r\n" +
	"Content-Disposition: attachment; filename=\"file.bin\"\r\n" +
	"\r\n" +
	"ATTACHMENT-DATA\r\n" +
	"--XYZ--\r\n"

func impSimpleBody(subject string) string {
	return "From: sender@example.org\r\n" +
		"To: rcpt@example.org\r\n" +
		"Subject: " + subject + "\r\n" +
		"Date: Wed, 11 May 2016 14:31:59 +0000\r\n" +
		"Content-Type: text/plain\r\n" +
		"\r\n" +
		"body of " + subject
}

var (
	impCertOnce sync.Once
	impCert     tls.Certificate
	impCertErr  error
)

// impStartServer starts an in-process IMAPS server trusted by the default TLS
// configuration and returns its host and port.
//
// The system cert pool is loaded only once per process, so a single
// self-signed certificate is generated and exposed through SSL_CERT_FILE
// before the first TLS handshake that uses the default roots.
func impStartServer(t *testing.T) (*impBackend, string, string) {
	t.Helper()

	impCertOnce.Do(func() {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			impCertErr = err
			return
		}
		tmpl := &x509.Certificate{
			SerialNumber:          big.NewInt(1),
			Subject:               pkix.Name{CommonName: "driplane imap test"},
			NotBefore:             time.Now().Add(-time.Hour),
			NotAfter:              time.Now().Add(24 * time.Hour),
			IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
			KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
			ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			BasicConstraintsValid: true,
			IsCA:                  true,
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			impCertErr = err
			return
		}
		certFile := filepath.Join(t.TempDir(), "ca.pem")
		if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
			impCertErr = err
			return
		}
		// the env var is needed only until the pool is loaded by the probe below
		t.Setenv("SSL_CERT_FILE", certFile)
		impCert = tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	})
	if impCertErr != nil {
		t.Fatal(impCertErr)
	}

	tlsCfg := &tls.Config{Certificates: []tls.Certificate{impCert}}
	l, err := tls.Listen("tcp", "127.0.0.1:0", tlsCfg)
	if err != nil {
		t.Fatal(err)
	}

	be := &impBackend{be: memory.New()}
	s := server.New(be)
	s.ErrorLog = impNopLogger{}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })

	host, port, _ := net.SplitHostPort(l.Addr().String())

	// the system cert pool is loaded only once per process: if something else
	// loaded it before SSL_CERT_FILE was set our CA is not trusted
	conn, err := tls.Dial("tcp", l.Addr().String(), &tls.Config{ServerName: host})
	if err != nil {
		t.Skipf("system cert pool already initialized, cannot trust the test CA: %s", err)
	}
	conn.Close()

	return be, host, port
}

type impNopLogger struct{}

func (impNopLogger) Printf(string, ...interface{}) {}
func (impNopLogger) Println(...interface{})        {}

func impNewFeeder(t *testing.T, conf map[string]string) (*Imap, chan *data.Message) {
	t.Helper()
	feeder, err := NewImapFeeder(conf)
	if err != nil {
		t.Fatalf("NewImapFeeder: %s", err)
	}
	f := feeder.(*Imap)
	bus := EventBus.New()
	f.setBus(bus)
	f.setName("imapfeeder")
	f.setRuleName("imaprule")
	f.setID(1)
	received := make(chan *data.Message, 100)
	bus.Subscribe(f.GetIdentifier(), func(msg *data.Message) {
		received <- msg
	})
	return f, received
}

func impConf(host, port string, extra map[string]string) map[string]string {
	c := map[string]string{
		"imap.host":     host,
		"imap.port":     port,
		"imap.username": "username",
		"imap.password": "password",
		"imap.timeout":  "5s",
	}
	for k, v := range extra {
		c[k] = v
	}
	return c
}

func impDrain(ch chan *data.Message) []*data.Message {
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

func impSubjects(msgs []*data.Message) []string {
	var s []string
	for _, m := range msgs {
		s = append(s, fmt.Sprintf("%v", m.GetMessage()))
	}
	return s
}

func TestNewImapFeederConfigErrors(t *testing.T) {
	// a port nobody listens on
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, closedPort, _ := net.SplitHostPort(l.Addr().String())
	l.Close()

	tests := []struct {
		name string
		conf map[string]string
		want string
	}{
		{"bad port", map[string]string{"imap.port": "abc"}, "port error"},
		{"bad freq", map[string]string{"imap.freq": "xx"}, "specified frequency cannot be parsed"},
		{"bad timeout", map[string]string{"imap.timeout": "xx"}, "specified timeout cannot be parsed"},
		{"bad batch", map[string]string{"imap.batch_size": "-1"}, "batch_size error"},
		{"zero batch", map[string]string{"imap.batch_size": "0"}, "batch_size cannot be 0"},
		{"connection refused", map[string]string{"imap.host": "127.0.0.1", "imap.port": closedPort, "imap.timeout": "2s"}, "connection error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := NewImapFeeder(tt.conf)
			if err == nil {
				t.Fatalf("expected error, got feeder %v", f)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error '%s' does not contain '%s'", err, tt.want)
			}
		})
	}
}

func TestNewImapFeederLoginFailure(t *testing.T) {
	_, host, port := impStartServer(t)
	conf := impConf(host, port, map[string]string{"imap.password": "wrong"})
	if _, err := NewImapFeeder(conf); err == nil || !strings.Contains(err.Error(), "connection error") {
		t.Fatalf("expected login error, got %v", err)
	}
}

func TestNewImapFeederConfig(t *testing.T) {
	_, host, port := impStartServer(t)

	f, _ := impNewFeeder(t, impConf(host, port, nil))
	if f.mailbox != "INBOX" || f.frequency != time.Minute || f.batchSize != 50 ||
		!f.startFromBeginning || f.enableAttachments || f.timeout != 5*time.Second {
		t.Errorf("unexpected defaults: %+v", f)
	}

	f, _ = impNewFeeder(t, impConf(host, port, map[string]string{
		"imap.mailbox":              "Other",
		"imap.freq":                 "10s",
		"imap.batch_size":           "7",
		"imap.start_from_beginning": "false",
		"imap.get_attachments":      "true",
	}))
	if f.mailbox != "Other" || f.frequency != 10*time.Second || f.batchSize != 7 ||
		f.startFromBeginning || !f.enableAttachments || f.host != host || f.username != "username" || f.password != "password" {
		t.Errorf("unexpected config: %+v", f)
	}
	if fmt.Sprintf("%d", f.port) != port {
		t.Errorf("port: got %d want %s", f.port, port)
	}
}

func TestImapFetchMessages(t *testing.T) {
	be, host, port := impStartServer(t)
	be.addMessage(t, impMultipartBody) // UID 7 (the memory backend already holds UID 6)

	// batch_size 1 forces one FETCH per UID
	f, received := impNewFeeder(t, impConf(host, port, map[string]string{
		"imap.batch_size":      "1",
		"imap.get_attachments": "true",
	}))

	if err := f.fetchMessages(); err != nil {
		t.Fatalf("fetchMessages: %s", err)
	}
	msgs := impDrain(received)
	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages (email, attachment, email), got %d: %v", len(msgs), impSubjects(msgs))
	}

	first := msgs[0]
	if first.GetMessage() != "A little message, just for you" {
		t.Errorf("unexpected subject %v", first.GetMessage())
	}
	checks := map[string]string{
		"from":               "<contact@example.org> ",
		"to":                 "<contact@example.org> ",
		"subject":            "A little message, just for you",
		"date":               "2016-05-11T14:31:59Z",
		"body":               "Hi there :)",
		"is_attachment":      "false",
		"source_feeder":      "imapfeeder",
		"source_feeder_rule": "imaprule",
	}
	for k, v := range checks {
		if got := first.GetExtra()[k]; got != v {
			t.Errorf("first message extra %s: got %v want %v", k, got, v)
		}
	}

	att := msgs[1]
	if att.GetExtra()["is_attachment"] != "true" || att.GetExtra()["attachment_filename"] != "file.bin" {
		t.Errorf("unexpected attachment extras: %v", att.GetExtra())
	}
	if b, ok := att.GetExtra()["attachment_body"].([]byte); !ok || strings.TrimSpace(string(b)) != "ATTACHMENT-DATA" {
		t.Errorf("unexpected attachment body: %#v", att.GetExtra()["attachment_body"])
	}

	mail := msgs[2]
	extraChecks := map[string]string{
		"from":          "<alice@example.org> Alice",
		"to":            "<bob@example.org> Bob",
		"cc":            "<carol@example.org> ",
		"subject":       "With attachment",
		"message_id":    "<attach@localhost>",
		"date":          "2016-05-12T08:00:00Z",
		"is_attachment": "false",
	}
	for k, v := range extraChecks {
		if got := mail.GetExtra()[k]; got != v {
			t.Errorf("multipart extra %s: got %v want %v", k, got, v)
		}
	}
	if body, _ := mail.GetExtra()["body"].(string); strings.TrimSpace(body) != "the text part" {
		t.Errorf("multipart body: %q", body)
	}
	if f.lastUID != 7 || f.uidValidity != 1 || !f.initialized {
		t.Errorf("unexpected state lastUID=%d uidValidity=%d initialized=%v", f.lastUID, f.uidValidity, f.initialized)
	}

	// nothing new: nothing propagated
	if err := f.fetchMessages(); err != nil {
		t.Fatalf("fetchMessages: %s", err)
	}
	if msgs := impDrain(received); len(msgs) != 0 {
		t.Fatalf("expected no messages, got %v", impSubjects(msgs))
	}

	// only the new email is propagated
	be.addMessage(t, impSimpleBody("third"))
	if err := f.fetchMessages(); err != nil {
		t.Fatalf("fetchMessages: %s", err)
	}
	msgs = impDrain(received)
	if len(msgs) != 1 || msgs[0].GetMessage() != "third" || msgs[0].GetExtra()["body"] != "body of third" {
		t.Fatalf("expected only 'third', got %v", impSubjects(msgs))
	}
	if f.lastUID != 8 {
		t.Errorf("lastUID: got %d want 8", f.lastUID)
	}

	// UIDVALIDITY changes: every email is fetched again
	be.set(func(b *impBackend) { b.uidValidity = 42 })
	if err := f.fetchMessages(); err != nil {
		t.Fatalf("fetchMessages: %s", err)
	}
	msgs = impDrain(received)
	if len(msgs) != 4 {
		t.Fatalf("expected 4 messages (3 emails + 1 attachment) after UIDVALIDITY change, got %v", impSubjects(msgs))
	}
	if f.uidValidity != 42 {
		t.Errorf("uidValidity: got %d", f.uidValidity)
	}
}

func TestImapFetchAttachmentsDisabled(t *testing.T) {
	be, host, port := impStartServer(t)
	be.addMessage(t, impMultipartBody)

	f, received := impNewFeeder(t, impConf(host, port, nil))
	if err := f.fetchMessages(); err != nil {
		t.Fatalf("fetchMessages: %s", err)
	}
	msgs := impDrain(received)
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %v", impSubjects(msgs))
	}
	for _, m := range msgs {
		if m.GetExtra()["is_attachment"] != "false" {
			t.Errorf("attachment propagated while disabled: %v", m.GetExtra())
		}
	}
}

func TestImapFetchNotFromBeginning(t *testing.T) {
	be, host, port := impStartServer(t)

	f, received := impNewFeeder(t, impConf(host, port, map[string]string{"imap.start_from_beginning": "false"}))
	if err := f.fetchMessages(); err != nil {
		t.Fatalf("fetchMessages: %s", err)
	}
	if msgs := impDrain(received); len(msgs) != 0 {
		t.Fatalf("existing emails must be skipped, got %v", impSubjects(msgs))
	}
	if f.lastUID != 6 {
		t.Errorf("lastUID: got %d want 6", f.lastUID)
	}

	be.addMessage(t, impSimpleBody("new one"))
	if err := f.fetchMessages(); err != nil {
		t.Fatalf("fetchMessages: %s", err)
	}
	msgs := impDrain(received)
	if len(msgs) != 1 || msgs[0].GetMessage() != "new one" {
		t.Fatalf("expected 'new one', got %v", impSubjects(msgs))
	}
}

func TestImapFetchWithoutUidNext(t *testing.T) {
	be, host, port := impStartServer(t)
	be.addMessage(t, impSimpleBody("second"))
	be.set(func(b *impBackend) { b.hideUidNext = true })

	f, received := impNewFeeder(t, impConf(host, port, nil))
	if err := f.fetchMessages(); err != nil {
		t.Fatalf("fetchMessages: %s", err)
	}
	msgs := impDrain(received)
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %v", impSubjects(msgs))
	}
	if f.lastUID != 7 {
		t.Errorf("lastUID: got %d want 7", f.lastUID)
	}

	// '8:*' returns the last email (RFC 3501 6.4.8): it must be filtered out
	if err := f.fetchMessages(); err != nil {
		t.Fatalf("fetchMessages: %s", err)
	}
	if msgs := impDrain(received); len(msgs) != 0 {
		t.Fatalf("expected no messages, got %v", impSubjects(msgs))
	}
	if f.lastUID != 7 {
		t.Errorf("lastUID: got %d want 7", f.lastUID)
	}
}

func TestImapFetchErrors(t *testing.T) {
	_, host, port := impStartServer(t)

	f, _ := impNewFeeder(t, impConf(host, port, map[string]string{"imap.mailbox": "DoesNotExist"}))
	if err := f.fetchMessages(); err == nil || !strings.Contains(err.Error(), "imap box select") {
		t.Errorf("expected select error, got %v", err)
	}

	f.password = "wrong"
	if err := f.fetchMessages(); err == nil || !strings.Contains(err.Error(), "imap connection") {
		t.Errorf("expected connection error, got %v", err)
	}
}

func TestImapParseMessageErrors(t *testing.T) {
	f := &Imap{}
	section := &imap.BodySectionName{Peek: true}

	if err := f.parseMessage(&imap.Message{Uid: 3}, section); err == nil || !strings.Contains(err.Error(), "envelope") {
		t.Errorf("expected envelope error, got %v", err)
	}

	email := &imap.Message{Uid: 3, Envelope: &imap.Envelope{Subject: "s"}, Body: map[*imap.BodySectionName]imap.Literal{}}
	if err := f.parseMessage(email, section); err == nil || !strings.Contains(err.Error(), "body") {
		t.Errorf("expected body error, got %v", err)
	}
}

func TestImapJoinAddresses(t *testing.T) {
	if got := joinAddresses(nil); got != "" {
		t.Errorf("empty list: got %q", got)
	}
	addrs := []*imap.Address{
		{PersonalName: "Alice", MailboxName: "alice", HostName: "example.org"},
		{MailboxName: "bob", HostName: "example.com"},
	}
	want := "<alice@example.org> Alice,<bob@example.com> "
	if got := joinAddresses(addrs); got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestImapStartStop(t *testing.T) {
	_, host, port := impStartServer(t)

	f, received := impNewFeeder(t, impConf(host, port, map[string]string{"imap.freq": "10ms"}))
	f.Start()
	if !f.IsRunning() {
		t.Fatal("feeder should be running")
	}

	select {
	case m := <-received:
		if m.GetMessage() != "A little message, just for you" {
			t.Errorf("unexpected message %v", m.GetMessage())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no message received")
	}

	f.Stop()
	if f.IsRunning() {
		t.Error("feeder should be stopped")
	}
	// a second Stop must not block even if nobody reads the channel
	f.Stop()

	// OnEvent is a no-op
	f.OnEvent(&data.Event{Type: "shutdown"})
	if f.IsRunning() {
		t.Error("OnEvent changed the state")
	}
}
