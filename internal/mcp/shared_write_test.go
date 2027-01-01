package mcp

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// waitSharedState polls like waitState, because SetEnabled and SetDeferred
// publish through the manager collector asynchronously.
func waitSharedState(t *testing.T, s *Shared, pred func([]ServerState) bool) []ServerState {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		states := s.States()
		if pred(states) {
			return states
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("states = %+v, never matched", s.States())
	return nil
}

func readMCPFile(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".ox", "mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestShouldPersistDisableWhenSetEnabledFalse(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"fake": {"command": "/bin/true"}, "other": {"command": "/bin/false"}}`)
	s := newSharedForTest(t, dir)

	if err := s.SetEnabled("fake", false); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if got := readMCPFile(t, dir); got != `{
  "fake": {
    "command": "/bin/true",
    "enabled": false
  },
  "other": {
    "command": "/bin/false"
  }
}
` {
		t.Fatalf("file = %s", got)
	}
	states := waitSharedState(t, s, func(s []ServerState) bool { return len(s) == 2 && s[0].Status == StatusDisabled })
	if len(states) != 2 || states[0].Status != StatusDisabled {
		t.Fatalf("states = %+v, want fake disabled", states)
	}
}

func TestShouldPersistEnableWhenSetEnabledTrue(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"fake": {"command": "/bin/true", "enabled": false}}`)
	s := newSharedForTest(t, dir)

	if err := s.SetEnabled("fake", true); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if got := readMCPFile(t, dir); got != `{
  "fake": {
    "command": "/bin/true",
    "enabled": true
  }
}
` {
		t.Fatalf("file = %s", got)
	}
}

func TestShouldRejectSetEnabledWhenServerUnknown(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"fake": {"command": "/bin/true"}}`)
	s := newSharedForTest(t, dir)
	before := readMCPFile(t, dir)

	err := s.SetEnabled("nope", false)
	if err == nil {
		t.Fatal("SetEnabled unknown server returned nil error")
	}
	if got := readMCPFile(t, dir); got != before {
		t.Fatalf("file changed to %s, want unchanged %s", got, before)
	}
}

func TestShouldPersistServerDeferredWhenSetDeferredAll(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"fake": {"command": "/bin/true", "deferred": {"search": false}}}`)
	s := newSharedForTest(t, dir)

	if err := s.SetDeferred("fake", "", false); err != nil {
		t.Fatalf("SetDeferred: %v", err)
	}
	if got := readMCPFile(t, dir); got != `{
  "fake": {
    "command": "/bin/true",
    "deferred": false
  }
}
` {
		t.Fatalf("file = %s", got)
	}
	states := waitSharedState(t, s, func(s []ServerState) bool {
		return len(s) == 1 && !s[0].Config.DeferredAll && len(s[0].Config.DeferredTools) == 0
	})
	if len(states) != 1 || states[0].Config.DeferredAll != false || len(states[0].Config.DeferredTools) != 0 {
		t.Fatalf("states = %+v, want deferred false with no overrides", states)
	}
}

func TestShouldPersistToolDeferredWhenSetDeferredOneTool(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"fake": {"command": "/bin/true"}}`)
	s := newSharedForTest(t, dir)

	if err := s.SetDeferred("fake", "search", false); err != nil {
		t.Fatalf("SetDeferred: %v", err)
	}
	if got := readMCPFile(t, dir); got != `{
  "fake": {
    "command": "/bin/true",
    "deferred": {
      "search": false
    }
  }
}
` {
		t.Fatalf("file = %s", got)
	}
	states := waitSharedState(t, s, func(s []ServerState) bool {
		return len(s) == 1 && s[0].Config.DeferredTools["search"] == false && len(s[0].Config.DeferredTools) == 1
	})
	if len(states) != 1 || states[0].Config.DeferredTools["search"] != false {
		t.Fatalf("states = %+v, want search override false", states)
	}
}

func TestShouldKeepDisabledServersAfterReload(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"fake": {"command": "/bin/true", "enabled": false}}`)
	s := newSharedForTest(t, dir)

	s.Reload()
	summaries := s.ServerSummaries()
	if len(summaries) != 1 || summaries[0].Name != "fake" || summaries[0].Status != "disabled" || summaries[0].Enabled {
		t.Fatalf("summaries = %+v, want one disabled fake", summaries)
	}
}
