package mcp

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
)

func TestShouldKeepOnlyTailWhenBufferOverflows(t *testing.T) {
	b := newTailBuffer(5)
	_, _ = b.Write([]byte("abcdefgh"))
	if got := b.String(); got != "defgh" {
		t.Fatalf("tail = %q, want defgh", got)
	}
}

func TestShouldReportFullWriteWhenBufferTrims(t *testing.T) {
	b := newTailBuffer(3)
	n, err := b.Write([]byte("abcdef"))
	if n != 6 || err != nil {
		t.Fatalf("Write = %d, %v; want 6, nil", n, err)
	}
}

func TestShouldTrimWhitespaceWhenReadingTail(t *testing.T) {
	b := newTailBuffer(16)
	_, _ = b.Write([]byte("  boom\n"))
	if got := b.String(); got != "boom" {
		t.Fatalf("tail = %q, want boom", got)
	}
}

func TestShouldExpandHomeWhenPathStartsWithTilde(t *testing.T) {
	if got := expandHome("~/bin/tool", "/home/me"); got != "/home/me/bin/tool" {
		t.Fatalf("got = %q", got)
	}
	if got := expandHome("~", "/home/me"); got != "/home/me" {
		t.Fatalf("got = %q", got)
	}
}

func TestShouldLeavePathAloneWhenTildeIsNotLeading(t *testing.T) {
	if got := expandHome("/usr/~/x", "/home/me"); got != "/usr/~/x" {
		t.Fatalf("got = %q", got)
	}
	if got := expandHome("~/x", ""); got != "~/x" {
		t.Fatalf("got = %q, want unchanged with no home", got)
	}
}

func TestShouldStartWithLegacyHandshakeWhenProtocolIsAuto(t *testing.T) {
	got := protocolAttempts(config.ProtocolAuto)
	if len(got) != 2 || got[0] != "2025-11-25" || got[1] != "2026-07-28" {
		t.Fatalf("attempts = %v", got)
	}
}

func TestShouldTryOnlyStatelessWhenProtocolIsStateless(t *testing.T) {
	got := protocolAttempts(config.ProtocolStateless2026)
	if len(got) != 1 || got[0] != "2026-07-28" {
		t.Fatalf("attempts = %v", got)
	}
}

func TestShouldRecogniseRejectedProtocolError(t *testing.T) {
	if !rejectedProtocol(errors.New(`unsupported protocol version: "2025-11-25"`)) {
		t.Fatal("want a rejected version to be recognised")
	}
	if rejectedProtocol(errors.New("connection refused")) {
		t.Fatal("want a connection error not to be taken as a version rejection")
	}
}

func TestShouldClassifyOnlyTransientStatuses(t *testing.T) {
	if !transient(httpStatusError{status: http.StatusTooManyRequests}) {
		t.Fatal("429 must be transient")
	}
	if !transient(httpStatusError{status: http.StatusServiceUnavailable}) {
		t.Fatal("503 must be transient")
	}
	if transient(httpStatusError{status: http.StatusNotImplemented}) {
		t.Fatal("501 must not be transient")
	}
	if transient(httpStatusError{status: http.StatusNotFound}) {
		t.Fatal("404 must not be transient")
	}
}

func TestShouldRetryTwiceWhenConnectFailsTransiently(t *testing.T) {
	attempts := 0
	err := retryConnect(context.Background(), func(context.Context) error {
		attempts++
		if attempts < 3 {
			return httpStatusError{status: http.StatusServiceUnavailable}
		}
		return nil
	}, func(int) time.Duration { return time.Millisecond })
	if err != nil {
		t.Fatalf("err = %v, want nil after the retries", err)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
}

func TestShouldNotRetryWhenConnectFailsPermanently(t *testing.T) {
	attempts := 0
	err := retryConnect(context.Background(), func(context.Context) error {
		attempts++
		return httpStatusError{status: http.StatusNotFound}
	}, func(int) time.Duration { return time.Millisecond })
	if err == nil {
		t.Fatal("want an error")
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
}

func TestShouldStopRetryingWhenContextIsDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	attempts := 0
	err := retryConnect(ctx, func(context.Context) error {
		attempts++
		cancel()
		return httpStatusError{status: http.StatusTooManyRequests}
	}, func(int) time.Duration { return time.Hour })
	if err == nil {
		t.Fatal("want an error")
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
}

func TestShouldMarkNeedsAuthWhenErrorIs401(t *testing.T) {
	if got := statusForErr(httpStatusError{status: http.StatusUnauthorized}); got != StatusNeedsAuth {
		t.Fatalf("status = %q, want %q", got, StatusNeedsAuth)
	}
}

func TestShouldMarkNeedsAuthWhenErrorIsSignInRequired(t *testing.T) {
	if got := statusForErr(signInRequiredError{name: "x"}); got != StatusNeedsAuth {
		t.Fatalf("status = %q, want %q", got, StatusNeedsAuth)
	}
}

func TestShouldMarkFailedWhenErrorIsNotAuth(t *testing.T) {
	if got := statusForErr(errors.New("connection refused")); got != StatusFailed {
		t.Fatalf("status = %q, want %q", got, StatusFailed)
	}
}

func TestShouldNameCredentialByServerAndURL(t *testing.T) {
	cfg := &config.MCPServer{Name: "sentry", URL: "https://mcp.sentry.dev/mcp"}
	if got := credentialID(cfg); got != "mcp:sentry@https://mcp.sentry.dev/mcp" {
		t.Fatalf("id = %q", got)
	}
}

func TestShouldNameCredentialByServerWhenURLIsEmpty(t *testing.T) {
	cfg := &config.MCPServer{Name: "local"}
	if got := credentialID(cfg); got != "mcp:local" {
		t.Fatalf("id = %q", got)
	}
}

func TestShouldFallBackToLegacyKeyWhenNewKeyIsMissing(t *testing.T) {
	store := &fakeCredStore{creds: map[string]config.Credential{
		"mcp:sentry": {Type: config.TypeOAuth, Access: "old"},
	}}
	cfg := &config.MCPServer{Name: "sentry", URL: "https://mcp.sentry.dev/mcp"}
	cred, ok, err := resolveCredential(store, cfg)
	if err != nil || !ok || cred.Access != "old" {
		t.Fatalf("cred = %+v ok = %v err = %v", cred, ok, err)
	}
}

func TestShouldPreferNewKeyWhenBothExist(t *testing.T) {
	store := &fakeCredStore{creds: map[string]config.Credential{
		"mcp:sentry":                            {Type: config.TypeOAuth, Access: "old"},
		"mcp:sentry@https://mcp.sentry.dev/mcp": {Type: config.TypeOAuth, Access: "new"},
	}}
	cfg := &config.MCPServer{Name: "sentry", URL: "https://mcp.sentry.dev/mcp"}
	cred, ok, _ := resolveCredential(store, cfg)
	if !ok || cred.Access != "new" {
		t.Fatalf("cred = %+v, want the new key", cred)
	}
}

func TestShouldDisableOAuthWhenAuthorizationHeaderIsSet(t *testing.T) {
	cfg := &config.MCPServer{
		Transport: config.TransportHTTP, URL: "https://x.test/mcp", OAuth: true,
		Headers: map[string]string{"authorization": "Bearer fixed"},
	}
	if usesOAuth(cfg) {
		t.Fatal("usesOAuth = true, want false with a fixed Authorization header")
	}
}

func TestShouldDisableOAuthWhenAuthProviderIsSet(t *testing.T) {
	cfg := &config.MCPServer{
		Transport: config.TransportHTTP, URL: "https://x.test/mcp", OAuth: true,
		AuthProvider: "github",
	}
	if usesOAuth(cfg) {
		t.Fatal("usesOAuth = true, want false with auth.provider")
	}
}

func TestShouldUseOAuthWhenConfiguredAndPlain(t *testing.T) {
	cfg := &config.MCPServer{Transport: config.TransportHTTP, URL: "https://x.test/mcp", OAuth: true}
	if !usesOAuth(cfg) {
		t.Fatal("usesOAuth = false, want true")
	}
}

func TestShouldNotBuildOAuthHandlerWhenOAuthOff(t *testing.T) {
	cfg := &config.MCPServer{Transport: config.TransportHTTP, URL: "https://x.test/mcp", OAuth: false}
	if h := newOAuthHandler(cfg, nil); h != nil {
		t.Fatalf("handler = %+v, want nil", h)
	}
}

func TestShouldReturnNilTokenSourceWhenNoCredentialStored(t *testing.T) {
	cfg := &config.MCPServer{Transport: config.TransportHTTP, URL: "https://x.test/mcp", OAuth: true}
	h := newOAuthHandler(cfg, &fakeCredStore{creds: map[string]config.Credential{}})
	ts, err := h.TokenSource(context.Background())
	if err != nil || ts != nil {
		t.Fatalf("ts = %v err = %v, want nil, nil", ts, err)
	}
}

func TestShouldRequireSignInWhenAuthorizeHasNoToken(t *testing.T) {
	cfg := &config.MCPServer{Transport: config.TransportHTTP, URL: "https://x.test/mcp", OAuth: true}
	h := newOAuthHandler(cfg, &fakeCredStore{creds: map[string]config.Credential{}})
	err := h.Authorize(context.Background(), nil, nil)
	var signIn signInRequiredError
	if !errors.As(err, &signIn) {
		t.Fatalf("err = %v, want a sign-in requirement", err)
	}
}

func TestShouldReturnTokenWhenCredentialIsStored(t *testing.T) {
	cfg := &config.MCPServer{Transport: config.TransportHTTP, URL: "https://x.test/mcp", OAuth: true}
	store := &fakeCredStore{creds: map[string]config.Credential{
		credentialID(cfg): {Type: config.TypeOAuth, Access: "tok", Refresh: "ref", Expires: time.Now().Add(time.Hour).Unix()},
	}}
	h := newOAuthHandler(cfg, store)
	ts, err := h.TokenSource(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tok, err := ts.Token()
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "tok" {
		t.Fatalf("access = %q, want tok", tok.AccessToken)
	}
}

func TestShouldMarkExpiredWhenExpiryPassed(t *testing.T) {
	now := time.Unix(1000, 0)
	if !expired(&config.Credential{Expires: 999}, now) {
		t.Fatal("want expired")
	}
	if expired(&config.Credential{Expires: 1001}, now) {
		t.Fatal("want not expired")
	}
	if expired(&config.Credential{}, now) {
		t.Fatal("want a credential without expiry to never expire")
	}
}

func TestShouldJoinCommandAndArgsWhenBuildingTarget(t *testing.T) {
	cfg := config.MCPServer{Transport: config.TransportStdio, Command: "uvx", Args: []string{"--from", "pkg"}}
	if got := targetOf(&cfg); got != "uvx --from pkg" {
		t.Fatalf("target = %q", got)
	}
}

func TestShouldUseURLWhenBuildingTarget(t *testing.T) {
	cfg := config.MCPServer{Transport: config.TransportHTTP, URL: "https://x.test/mcp"}
	if got := targetOf(&cfg); got != "https://x.test/mcp" {
		t.Fatalf("target = %q", got)
	}
}

func TestShouldRecordDeferredForOneTool(t *testing.T) {
	cfg := config.MCPServer{DeferredAll: true}
	applyDeferred(&cfg, "search", false)
	if cfg.DeferredFor("search") {
		t.Fatal("search deferred = true, want false")
	}
	if !cfg.DeferredFor("other") {
		t.Fatal("other deferred = false, want the server default true")
	}
}

func TestShouldRecordDeferredForWholeServer(t *testing.T) {
	cfg := config.MCPServer{DeferredAll: true, DeferredTools: map[string]bool{"search": false}}
	applyDeferred(&cfg, "", false)
	if cfg.DeferredFor("search") || cfg.DeferredFor("other") {
		t.Fatalf("cfg = %+v, want every tool advertised", cfg)
	}
}

func TestShouldReportOAuthAuthInfoWhenSignedIn(t *testing.T) {
	cfg := config.MCPServer{Transport: config.TransportHTTP, URL: "https://x.test/mcp", OAuth: true}
	store := &fakeCredStore{creds: map[string]config.Credential{
		credentialID(&cfg): {Type: config.TypeOAuth, Access: "tok", Source: "keyring"},
	}}
	info := authInfoOf(&cfg, store)
	if info.Method != AuthOAuth || !info.SignedIn || info.Source != "keyring" {
		t.Fatalf("info = %+v", info)
	}
}

func TestShouldReportOAuthAuthInfoWhenNotSignedIn(t *testing.T) {
	cfg := config.MCPServer{Transport: config.TransportHTTP, URL: "https://x.test/mcp", OAuth: true}
	info := authInfoOf(&cfg, &fakeCredStore{creds: map[string]config.Credential{}})
	if info.Method != AuthOAuth || info.SignedIn {
		t.Fatalf("info = %+v", info)
	}
}

func TestShouldReportProviderAuthInfoWhenAuthProviderSet(t *testing.T) {
	cfg := config.MCPServer{Transport: config.TransportHTTP, URL: "https://x.test/mcp", AuthProvider: "github"}
	if got := authInfoOf(&cfg, nil).Method; got != AuthProvider {
		t.Fatalf("method = %q, want provider", got)
	}
}

func TestShouldReportKeyAuthInfoWhenAPIKeySet(t *testing.T) {
	cfg := config.MCPServer{Transport: config.TransportHTTP, URL: "https://x.test/mcp", APIKey: "$K"}
	if got := authInfoOf(&cfg, nil).Method; got != AuthKey {
		t.Fatalf("method = %q, want key", got)
	}
}

func TestShouldReportNoAuthWhenPlainServer(t *testing.T) {
	cfg := config.MCPServer{Transport: config.TransportStdio, Command: "/bin/true"}
	if got := authInfoOf(&cfg, nil).Method; got != AuthNone {
		t.Fatalf("method = %q, want none", got)
	}
}

// fakeCredStore is an in-memory CredentialStore. Honesty: it holds the same
// config.Credential shape the real resolver returns, so a field the resolver
// fills but the double drops shows up as a failing test.
type fakeCredStore struct {
	creds map[string]config.Credential
}

func (f *fakeCredStore) SaveCredential(providerID string, cred *config.Credential) error {
	if f.creds == nil {
		f.creds = map[string]config.Credential{}
	}
	f.creds[providerID] = *cred
	return nil
}

func (f *fakeCredStore) ResolveCredential(providerID, cfgKey string) (config.Credential, bool, error) {
	cred, ok := f.creds[providerID]
	return cred, ok, nil
}
