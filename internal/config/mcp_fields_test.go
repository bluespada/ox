package config

import (
	"os"
	"path/filepath"
	"testing"
)

func loadOne(t *testing.T, body string) MCPResult {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, body)
	return LoadMCPFiles([]MCPPath{{Path: path}})
}

func TestShouldDefaultProtocolAndRequestTimeoutWhenAbsent(t *testing.T) {
	res := loadOne(t, `{"s":{"command":"/bin/true"}}`)
	if len(res.Servers) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
	if res.Servers[0].Protocol != ProtocolAuto {
		t.Fatalf("protocol = %q, want %q", res.Servers[0].Protocol, ProtocolAuto)
	}
	if res.Servers[0].RequestTimeoutMs != 60000 {
		t.Fatalf("requestTimeoutMs = %d, want 60000", res.Servers[0].RequestTimeoutMs)
	}
}

func TestShouldAcceptStatelessProtocolWhenDeclared(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","protocol":"2026-07-28"}}`)
	if len(res.Servers) != 1 || res.Servers[0].Protocol != ProtocolStateless2026 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenProtocolUnknown(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","protocol":"1999-01-01"}}`)
	if len(res.Servers) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenRequestTimeoutNotPositive(t *testing.T) {
	res := loadOne(t, `{"s":{"command":"/bin/true","requestTimeoutMs":0}}`)
	if len(res.Servers) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldEnableOAuthWhenObjectGiven(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","oauth":{"clientId":"abc","scope":"read"}}}`)
	if len(res.Servers) != 1 {
		t.Fatalf("skipped = %+v", res.Skipped)
	}
	srv := res.Servers[0]
	if !srv.OAuth {
		t.Fatal("oauth = false, want the object to enable it")
	}
	if srv.OAuthConfig == nil || srv.OAuthConfig.ClientID != "abc" || srv.OAuthConfig.Scope != "read" {
		t.Fatalf("oauthConfig = %+v", srv.OAuthConfig)
	}
	if srv.OAuthConfig.ClientRegistration != OAuthRegistrationAuto {
		t.Fatalf("registration = %q, want auto", srv.OAuthConfig.ClientRegistration)
	}
}

func TestShouldDisableOAuthWhenFalseGiven(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","oauth":false}}`)
	if len(res.Servers) != 1 || res.Servers[0].OAuth || res.Servers[0].OAuthConfig != nil {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenOAuthNotObjectOrBool(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","oauth":"yes"}}`)
	if len(res.Servers) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenOAuthRegistrationUnknown(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","oauth":{"clientRegistration":"magic"}}}`)
	if len(res.Servers) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenCIMDCombinesWithClientID(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","oauth":{"clientRegistration":"cimd","clientId":"abc","callbackUrl":"http://127.0.0.1:8765/callback"}}}`)
	if len(res.Servers) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenCIMDHasNoLoopbackCallback(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","oauth":{"clientRegistration":"cimd","callbackUrl":"https://evil.test/callback"}}}`)
	if len(res.Servers) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldAcceptCIMDWhenLoopbackCallbackCallbackPath(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","oauth":{"clientRegistration":"cimd","callbackUrl":"http://127.0.0.1:8765/callback"}}}`)
	if len(res.Servers) != 1 || res.Servers[0].OAuthConfig.ClientRegistration != OAuthRegistrationCIMD {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenCallbackURLNotLoopbackHTTP(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","oauth":{"callbackUrl":"https://x.test/callback"}}}`)
	if len(res.Servers) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenAuthServerMetadataNotHTTPS(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","oauth":{"authServerMetadataUrl":"http://x.test/meta"}}}`)
	if len(res.Servers) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldAcceptAuthServerMetadataOverHTTPSAndLoopback(t *testing.T) {
	res := loadOne(t, `{"a":{"url":"https://x.test/mcp","oauth":{"authServerMetadataUrl":"https://x.test/meta"}},"b":{"url":"http://127.0.0.1:1/mcp","oauth":{"authServerMetadataUrl":"http://127.0.0.1:1/meta"}}}`)
	if len(res.Servers) != 2 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenOAuthCallbackPortOutOfRange(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","oauth":{"callbackPort":70000}}}`)
	if len(res.Servers) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldReadAuthProviderWhenPresent(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","auth":{"provider":"github"}}}`)
	if len(res.Servers) != 1 || res.Servers[0].AuthProvider != "github" {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenAuthProviderEmpty(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"https://x.test/mcp","auth":{}}}`)
	if len(res.Servers) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldSkipServerWhenAuthProviderSendsToHTTP(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"http://x.test/mcp","auth":{"provider":"github"}}}`)
	if len(res.Servers) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldAcceptAuthProviderOnLoopbackHTTP(t *testing.T) {
	res := loadOne(t, `{"s":{"url":"http://localhost:8080/mcp","auth":{"provider":"github"}}}`)
	if len(res.Servers) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldDropOAuthAndAuthProviderWhenTransportIsStdio(t *testing.T) {
	res := loadOne(t, `{"s":{"command":"/bin/true"}}`)
	if len(res.Servers) != 1 || res.Servers[0].OAuthConfig != nil || res.Servers[0].AuthProvider != "" {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
}

func TestShouldRoundTripNewFieldsThroughUpsert(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	srv := MCPServer{
		Name: "remote", Transport: TransportHTTP, URL: "https://x.test/mcp",
		Enabled: true, OAuth: true,
		OAuthConfig:  &MCPOAuth{ClientID: "abc", Scope: "read", ClientRegistration: OAuthRegistrationDCR},
		AuthProvider: "github",
		Protocol:     ProtocolStateless2026, RequestTimeoutMs: 5000,
		TimeoutMs: DefaultMCPTimeoutMs,
	}
	if err := UpsertMCPServer(path, &srv); err != nil {
		t.Fatal(err)
	}
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
	got := res.Servers[0]
	if got.Protocol != ProtocolStateless2026 || got.RequestTimeoutMs != 5000 || got.AuthProvider != "github" {
		t.Fatalf("got = %+v", got)
	}
	if got.OAuthConfig == nil || got.OAuthConfig.ClientID != "abc" || got.OAuthConfig.Scope != "read" || got.OAuthConfig.ClientRegistration != OAuthRegistrationDCR {
		t.Fatalf("oauthConfig = %+v", got.OAuthConfig)
	}
}

func TestShouldWriteOnlyEnabledWhenToggling(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, `{"s":{"command":"/bin/true","args":["a"],"description":"keep me","deferred":false}}`)
	if err := SetMCPEnabled(path, "s", false); err != nil {
		t.Fatal(err)
	}
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 {
		t.Fatalf("servers = %+v skipped = %+v", res.Servers, res.Skipped)
	}
	got := res.Servers[0]
	if got.Enabled {
		t.Fatal("enabled = true, want false")
	}
	if got.Description != "keep me" || got.Command != "/bin/true" || len(got.Args) != 1 || got.Args[0] != "a" {
		t.Fatalf("got = %+v, want the other keys kept", got)
	}
	if got.DeferredFor("any") {
		t.Fatal("deferred = true, want the false value kept")
	}
}

func TestShouldReportErrorWhenTogglingUnknownServer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, `{"s":{"command":"/bin/true"}}`)
	if err := SetMCPEnabled(path, "nope", true); err == nil {
		t.Fatal("want an error for an unknown server")
	}
}

func TestShouldWriteDeferredObjectWhenToolOverrideGiven(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, `{"s":{"command":"/bin/true"}}`)
	if err := SetMCPDeferred(path, "s", true, map[string]bool{"search": false}); err != nil {
		t.Fatal(err)
	}
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || res.Servers[0].DeferredFor("search") || !res.Servers[0].DeferredFor("other") {
		t.Fatalf("servers = %+v", res.Servers)
	}
}

func TestShouldWriteDeferredBoolWhenNoOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, `{"s":{"command":"/bin/true"}}`)
	if err := SetMCPDeferred(path, "s", false, nil); err != nil {
		t.Fatal(err)
	}
	res := LoadMCPFiles([]MCPPath{{Path: path}})
	if len(res.Servers) != 1 || res.Servers[0].DeferredFor("anything") {
		t.Fatalf("servers = %+v", res.Servers)
	}
}

func TestShouldKeepOtherEntriesWhenToggling(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeMCPFile(t, path, `{"s":{"command":"/bin/true"},"other":{"url":"https://x.test/mcp"}}`)
	if err := SetMCPEnabled(path, "s", false); err != nil {
		t.Fatal(err)
	}
	if !containsString(string(mustRead(t, path)), "https://x.test/mcp") {
		t.Fatalf("file = %s, want the other entry kept", mustRead(t, path))
	}
}

func TestShouldReportErrorWhenDeferredTargetMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	if err := SetMCPDeferred(path, "nope", true, nil); err == nil {
		t.Fatal("want an error for a missing file")
	}
}

func TestShouldReportErrorWhenEnabledTargetMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	_ = os.Remove(path)
	if err := SetMCPEnabled(path, "s", true); err == nil {
		t.Fatal("want an error for a missing file")
	}
}

func containsString(haystack, needle string) bool {
	return needle == "" || (len(haystack) >= len(needle) && indexOf(haystack, needle) >= 0)
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
