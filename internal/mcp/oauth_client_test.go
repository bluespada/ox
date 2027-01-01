package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
)

// oauthServer is a minimal authorization server: it serves metadata, hands out
// a fresh client on registration, and only accepts a refresh from the client
// its refresh token was issued to.
type oauthServer struct {
	t             *testing.T
	registrations int
	issuedTo      string
	nextClient    int
	lastRefresh   string
	srv           *httptest.Server
}

func newOAuthServer(t *testing.T) *oauthServer {
	t.Helper()
	o := &oauthServer{t: t}
	o.srv = httptest.NewServer(http.HandlerFunc(o.serve))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *oauthServer) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/.well-known/oauth-protected-resource/mcp":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resource":              o.srv.URL + "/mcp",
			"authorization_servers": []string{o.srv.URL},
		})
	case "/.well-known/oauth-authorization-server":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"authorization_endpoint": o.srv.URL + "/authorize",
			"token_endpoint":         o.srv.URL + "/token",
			"registration_endpoint":  o.srv.URL + "/register",
		})
	case "/register":
		o.registrations++
		o.nextClient++
		_ = json.NewEncoder(w).Encode(map[string]any{
			"client_id": "client-" + string(rune('0'+o.nextClient)),
		})
	case "/token":
		_ = r.ParseForm()
		o.lastRefresh = r.Form.Get("refresh_token")
		if r.Form.Get("client_id") != o.issuedTo {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Client ID mismatch"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "fresh-access",
			"expires_in":   3600,
		})
	}
}

// TestShouldRefreshWithClientTheTokensWereIssuedTo is the regression: a
// reconnect must not register a new client and then refresh with its id,
// because the provider binds the refresh token to the client that requested it.
func TestShouldRefreshWithClientTheTokensWereIssuedTo(t *testing.T) {
	srv := newOAuthServer(t)
	cfg := &config.MCPServer{
		Name:      "s",
		Transport: config.TransportHTTP,
		URL:       srv.srv.URL + "/mcp",
		OAuth:     true,
	}
	store := &fakeCredStore{creds: map[string]config.Credential{
		credentialID(cfg): {
			Type:         config.TypeOAuth,
			Access:       "stale",
			Refresh:      "refresh-1",
			Expires:      time.Now().Add(-time.Hour).Unix(),
			ClientID:     "issued-client",
			ClientSecret: "",
		},
	}}
	srv.issuedTo = "issued-client"

	h := newOAuthHandler(cfg, store)
	ts, err := h.TokenSource(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tok, err := ts.Token()
	if err != nil {
		t.Fatalf("Token err = %v; the refresh must use the stored client", err)
	}
	if tok.AccessToken != "fresh-access" {
		t.Fatalf("access = %q, want fresh-access", tok.AccessToken)
	}
	if srv.registrations != 0 {
		t.Fatalf("registrations = %d, want 0: a stored client must not be re-registered", srv.registrations)
	}
}

// TestShouldKeepClientOnRefreshedCredential guards the second half: the client
// must survive the save, or the next refresh would lose it again.
func TestShouldKeepClientOnRefreshedCredential(t *testing.T) {
	srv := newOAuthServer(t)
	cfg := &config.MCPServer{
		Name:      "s",
		Transport: config.TransportHTTP,
		URL:       srv.srv.URL + "/mcp",
		OAuth:     true,
	}
	store := &fakeCredStore{creds: map[string]config.Credential{
		credentialID(cfg): {
			Type:     config.TypeOAuth,
			Access:   "stale",
			Refresh:  "refresh-1",
			Expires:  time.Now().Add(-time.Hour).Unix(),
			ClientID: "issued-client",
		},
	}}
	srv.issuedTo = "issued-client"

	h := newOAuthHandler(cfg, store)
	ts, err := h.TokenSource(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ts.Token(); err != nil {
		t.Fatal(err)
	}
	saved := store.creds[credentialID(cfg)]
	if saved.ClientID != "issued-client" {
		t.Fatalf("saved client_id = %q, want issued-client", saved.ClientID)
	}
}

// TestShouldNameProviderErrorWhenExchangeFails covers the reporting half: the
// daemon log must say why, not just "token exchange failed".
func TestShouldNameProviderErrorWhenExchangeFails(t *testing.T) {
	srv := newOAuthServer(t)
	cfg := &config.MCPServer{Name: "s", Transport: config.TransportHTTP, URL: srv.srv.URL + "/mcp", OAuth: true}
	store := &fakeCredStore{creds: map[string]config.Credential{
		credentialID(cfg): {
			Type:     config.TypeOAuth,
			Access:   "stale",
			Refresh:  "refresh-1",
			Expires:  time.Now().Add(-time.Hour).Unix(),
			ClientID: "wrong-client",
		},
	}}
	srv.issuedTo = "issued-client"

	h := newOAuthHandler(cfg, store)
	ts, err := h.TokenSource(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = ts.Token()
	if err == nil {
		t.Fatal("want an error from a rejected refresh")
	}
	if !strings.Contains(err.Error(), "invalid_grant") || !strings.Contains(err.Error(), "Client ID mismatch") {
		t.Fatalf("err = %v, want the provider error code and description", err)
	}
}
