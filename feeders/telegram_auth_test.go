package feeders

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
)

// tgWithStdin replaces os.Stdin with a file containing content for the
// duration of the test.
func tgWithStdin(t *testing.T, content string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = f
	t.Cleanup(func() {
		os.Stdin = old
		_ = f.Close()
	})
}

func TestTerminalSignUp(t *testing.T) {
	info, err := Terminal{}.SignUp(context.Background())
	if err == nil {
		t.Error("expected sign up to be unsupported")
	}
	if info != (auth.UserInfo{}) {
		t.Errorf("expected empty user info, got %+v", info)
	}
}

func TestTerminalAcceptTermsOfService(t *testing.T) {
	tos := tg.HelpTermsOfService{Text: "terms"}
	err := Terminal{}.AcceptTermsOfService(context.Background(), tos)
	var sr *auth.SignUpRequired
	if !errors.As(err, &sr) {
		t.Fatalf("expected *auth.SignUpRequired, got %T (%v)", err, err)
	}
	if sr.TermsOfService.Text != "terms" {
		t.Errorf("terms of service not propagated: %+v", sr.TermsOfService)
	}
}

func TestTerminalPhoneConfigured(t *testing.T) {
	p, err := Terminal{PhoneNumber: "+1234"}.Phone(context.Background())
	if err != nil || p != "+1234" {
		t.Errorf("expected configured phone, got %q, %v", p, err)
	}
}

func TestTerminalPhoneFromStdin(t *testing.T) {
	tgWithStdin(t, "  +39555 \n")
	p, err := Terminal{}.Phone(context.Background())
	if err != nil || p != "+39555" {
		t.Errorf("expected phone from stdin, got %q, %v", p, err)
	}
}

func TestTerminalPhoneStdinError(t *testing.T) {
	tgWithStdin(t, "no newline")
	if _, err := (Terminal{}).Phone(context.Background()); err == nil {
		t.Error("expected error on EOF")
	}
}

func TestTerminalCode(t *testing.T) {
	tgWithStdin(t, "12345\n")
	c, err := Terminal{}.Code(context.Background(), &tg.AuthSentCode{})
	if err != nil || c != "12345" {
		t.Errorf("expected code 12345, got %q, %v", c, err)
	}
}

func TestTerminalCodeStdinError(t *testing.T) {
	tgWithStdin(t, "")
	if _, err := (Terminal{}).Code(context.Background(), &tg.AuthSentCode{}); err == nil {
		t.Error("expected error on EOF")
	}
}

func TestTerminalPasswordNotATerminal(t *testing.T) {
	// stdin is a regular file, so reading a password must fail.
	tgWithStdin(t, "secret\n")
	if _, err := (Terminal{}).Password(context.Background()); err == nil {
		t.Error("expected error when stdin is not a terminal")
	}
}
