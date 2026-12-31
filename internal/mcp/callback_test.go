package mcp

import (
	"testing"

	"github.com/bluespada/ox/internal/config"
)

func TestShouldBindAnyFreePortWhenCallbackPortIsUnset(t *testing.T) {
	l, err := ListenForRedirectAt(0)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if l.URL() == "" {
		t.Fatal("URL = empty, want the bound loopback address")
	}
}

func TestShouldRefuseCallbackPortWhenItIsTaken(t *testing.T) {
	first, err := ListenForRedirect()
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	port, err := callbackPort(first.URL())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ListenForRedirectAt(port); err == nil {
		t.Fatalf("second listener on port %d succeeded, want it refused", port)
	}
}

func TestShouldUseConfiguredCallbackURIVerbatim(t *testing.T) {
	cfg := &config.MCPServer{OAuthConfig: &config.MCPOAuth{CallbackURL: "http://127.0.0.1:9999/callback"}}
	l, err := redirectListenerFor(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if got := l.URL(); got != "http://127.0.0.1:9999/callback" {
		t.Fatalf("URL = %q, want the configured callbackUrl verbatim", got)
	}
}

func TestShouldUseConfiguredCallbackPortWhenNoCallbackURL(t *testing.T) {
	cfg := &config.MCPServer{OAuthConfig: &config.MCPOAuth{CallbackPort: 0}}
	l, err := redirectListenerFor(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if got := l.URL(); got == "" || got[len(got)-len("/callback"):] != "/callback" {
		t.Fatalf("URL = %q, want a loopback callback url", got)
	}
}

func TestShouldReadPortFromCallbackURL(t *testing.T) {
	port, err := callbackPort("http://127.0.0.1:8765/callback")
	if err != nil || port != 8765 {
		t.Fatalf("port = %d err = %v, want 8765", port, err)
	}
}
