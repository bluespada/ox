package mcp

import (
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/protocol"
)

type bothStore struct{ *fakeCredStore }

func (b *bothStore) Resolve(id, cfgKey string) (string, error) {
	if c, ok := b.creds[id]; ok {
		return c.Key, nil
	}
	return cfgKey, nil
}

func newSharedWithCreds(t *testing.T, dir string, store *fakeCredStore) *Shared {
	t.Helper()
	s := NewShared(t.Context(), dir, &bothStore{store})
	t.Cleanup(s.Close)
	return s
}

func TestShouldStoreTokenAndReconnectWhenSetToken(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"remote": {"type": "http", "url": "https://x.test/mcp", "enabled": false}}`)
	store := &fakeCredStore{creds: map[string]config.Credential{}}
	s := newSharedWithCreds(t, dir, store)
	if err := s.SetToken("remote", "sekret-token"); err != nil {
		t.Fatalf("SetToken: %v", err)
	}
	cred, ok := store.creds["mcp:remote"]
	if !ok || cred.Type != config.TypeAPIKey || cred.Key != "sekret-token" {
		t.Fatalf("cred = %+v ok=%v, want api_key sekret-token under mcp:remote", cred, ok)
	}
	if strings.Contains(readMCPFile(t, dir), "sekret-token") {
		t.Fatal("token leaked into mcp.json")
	}
}

func TestShouldRejectEmptyTokenWhenSetToken(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"remote": {"type": "http", "url": "https://x.test/mcp", "enabled": false}}`)
	s := newSharedWithCreds(t, dir, &fakeCredStore{creds: map[string]config.Credential{}})
	if err := s.SetToken("remote", "  "); err == nil {
		t.Fatal("want empty token error")
	}
}

func TestShouldRejectTokenForStdioServerWhenSetToken(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"local": {"command": "/bin/true"}}`)
	s := newSharedWithCreds(t, dir, &fakeCredStore{creds: map[string]config.Credential{}})
	if err := s.SetToken("local", "tok"); err == nil {
		t.Fatal("want stdio token error")
	}
}

func TestShouldDeleteEntryAndDropStateWhenRemove(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"a": {"command": "/bin/true", "enabled": false}, "b": {"command": "/bin/false", "enabled": false}}`)
	s := newSharedForTest(t, dir)
	if err := s.Remove("a"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	states := waitSharedState(t, s, func(st []ServerState) bool { return len(st) == 1 && st[0].Name == "b" })
	if len(states) != 1 || states[0].Name != "b" {
		t.Fatalf("states = %+v, want only b", states)
	}
	if strings.Contains(readMCPFile(t, dir), "\"a\"") {
		t.Fatal("a still in file")
	}
}

func TestShouldRejectUnknownServerWhenRemove(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"a": {"command": "/bin/true", "enabled": false}}`)
	s := newSharedForTest(t, dir)
	if err := s.Remove("nope"); err == nil {
		t.Fatal("want unknown server error")
	}
}

func TestShouldPersistAndPublishWhenAdd(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"a": {"command": "/bin/true", "enabled": false}}`)
	s := newSharedForTest(t, dir)
	if err := s.Add(protocol.MCPAddSpec{Name: "added", URL: "https://added.test/mcp", Enabled: false}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	states := waitSharedState(t, s, func(st []ServerState) bool { return len(st) == 2 })
	found := false
	for _, st := range states {
		if st.Name == "added" && st.Config.URL == "https://added.test/mcp" {
			found = true
		}
	}
	if !found {
		t.Fatalf("states = %+v, want added published", states)
	}
	if !strings.Contains(readMCPFile(t, dir), "added.test") {
		t.Fatal("added server not in file")
	}
}

func TestShouldRejectAddWithoutURLOrCommand(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{}`)
	s := newSharedForTest(t, dir)
	if err := s.Add(protocol.MCPAddSpec{Name: "x", Enabled: true}); err == nil {
		t.Fatal("want url/command error")
	}
}

func TestShouldRejectSecondSignInWhileAuthURLPresent(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"remote": {"type": "http", "url": "https://x.test/mcp"}}`)
	s := newSharedWithCreds(t, dir, &fakeCredStore{creds: map[string]config.Credential{}})
	mgr := s.manager()
	mgr.setSignIn("remote", "https://auth.test/start", true, StatusSigningIn, "")
	waitSharedState(t, s, func(st []ServerState) bool { return len(st) > 0 && st[0].AuthURL == "https://auth.test/start" })
	if err := s.StartSignIn("remote"); err == nil {
		t.Fatal("want already signing in error")
	}
}

func TestShouldRejectSignInForStdioServer(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"local": {"command": "/bin/true"}}`)
	s := newSharedWithCreds(t, dir, &fakeCredStore{creds: map[string]config.Credential{}})
	if err := s.StartSignIn("local"); err == nil {
		t.Fatal("want stdio sign-in error")
	}
}

func BenchmarkSetTokenRejectEmpty(b *testing.B) {
	s := &Shared{}
	for i := 0; i < b.N; i++ {
		_ = s.SetToken("x", "")
	}
}
