package sessions

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestStoreFaults(t *testing.T) {
	t.Run("should_copy_entries_into_fork_when_source_entries_are_mutated_after_fork", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")
		msg := transport.Message{
			Role:      transport.RoleAssistant,
			ToolCalls: []transport.ToolCall{{ID: "call_1", Name: "codemode", Arguments: json.RawMessage(`{"code":"x"}`)}},
		}
		mustAppendMessage(t, s, &msg, MessageMeta{Usage: &transport.Usage{Input: 10, Output: 5}})
		target := s.Entries()[0].ID
		fork, err := s.Fork(target)
		if err != nil {
			t.Fatalf("Fork() error = %v", err)
		}
		t.Cleanup(func() { _ = fork.Close() })
		s.entries[0].Usage.Input = 999
		s.entries[0].Message.ToolCalls[0].Arguments[0] = '['

		entries := fork.Entries()
		if entries[0].Usage.Input != 10 {
			t.Fatalf("fork usage = %+v, want input 10", entries[0].Usage)
		}
		if string(entries[0].Message.ToolCalls[0].Arguments) != `{"code":"x"}` {
			t.Fatalf("fork arguments = %s, want original", entries[0].Message.ToolCalls[0].Arguments)
		}
	})

	t.Run("should_ignore_torn_trailing_log_line_when_reopened", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		mustAppend(t, s, "hi", "hello")
		logPath := s.logPath
		id := s.ID()
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatalf("OpenFile() error = %v", err)
		}
		if _, err := f.WriteString(`{"id":"partial","seq":99`); err != nil {
			t.Fatalf("WriteString() error = %v", err)
		}
		if err := f.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}

		reopened, err := OpenStore(root, id, testOptions())
		if err != nil {
			t.Fatalf("OpenStore() error = %v", err)
		}
		t.Cleanup(func() { _ = reopened.Close() })
		if got, want := reopened.Transcript(), transcriptOf("hi", "hello"); !reflect.DeepEqual(got, want) {
			t.Fatalf("transcript = %+v, want %+v", got, want)
		}
		mustAppend(t, reopened, "after", "recovery")
		want := []transport.Message{
			{Role: transport.RoleUser, Text: "hi"},
			{Role: transport.RoleAssistant, Text: "hello"},
			{Role: transport.RoleUser, Text: "after"},
			{Role: transport.RoleAssistant, Text: "recovery"},
		}
		if got := reopened.Transcript(); !reflect.DeepEqual(got, want) {
			t.Fatalf("transcript after append = %+v, want %+v", got, want)
		}
	})

	t.Run("should_fail_closed_when_log_line_has_seq_gap", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		logPath := s.logPath
		id := s.ID()
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		line := `{"id":"e-1","seq":2,"kind":"message","message":{"role":"user","text":"hi"},"time":"2026-01-02T03:04:05Z"}` + "\n"
		if err := os.WriteFile(logPath, []byte(line), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}

		_, err := OpenStore(root, id, testOptions())
		if !errors.Is(err, ErrCorrupt) {
			t.Fatalf("OpenStore() error = %v, want ErrCorrupt", err)
		}
	})

	t.Run("should_fail_closed_when_log_line_repeats_an_entry_id", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		logPath := s.logPath
		id := s.ID()
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		lines := `{"id":"e-1","seq":1,"kind":"message","message":{"role":"user","text":"hi"},"time":"2026-01-02T03:04:05Z"}` + "\n" +
			`{"id":"e-1","seq":2,"parentId":"e-1","kind":"message","message":{"role":"assistant","text":"yo"},"time":"2026-01-02T03:04:05Z"}` + "\n"
		if err := os.WriteFile(logPath, []byte(lines), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}

		_, err := OpenStore(root, id, testOptions())
		if !errors.Is(err, ErrCorrupt) {
			t.Fatalf("OpenStore() error = %v, want ErrCorrupt", err)
		}
	})

	t.Run("should_fail_closed_when_log_line_has_tool_entry_without_call_identity", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		logPath := s.logPath
		id := s.ID()
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		line := `{"id":"e-1","seq":1,"kind":"message","message":{"role":"tool","text":"out"},"time":"2026-01-02T03:04:05Z"}` + "\n"
		if err := os.WriteFile(logPath, []byte(line), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}

		_, err := OpenStore(root, id, testOptions())
		if !errors.Is(err, ErrCorrupt) {
			t.Fatalf("OpenStore() error = %v, want ErrCorrupt", err)
		}
	})

	t.Run("should_fail_closed_when_log_line_has_invalid_tool_arguments", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		logPath := s.logPath
		id := s.ID()
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		line := `{"id":"e-1","seq":1,"kind":"message","message":{"role":"assistant","toolCalls":[{"id":"call_1","name":"codemode","arguments":` + "{bad" + `}]},"time":"2026-01-02T03:04:05Z"}` + "\n"
		if err := os.WriteFile(logPath, []byte(line), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}

		_, err := OpenStore(root, id, testOptions())
		if !errors.Is(err, ErrCorrupt) {
			t.Fatalf("OpenStore() error = %v, want ErrCorrupt", err)
		}
	})

	t.Run("should_keep_memory_unchanged_when_log_write_fails", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		mustAppend(t, s, "hi", "hello")
		id := s.ID()
		if err := s.log.Close(); err != nil {
			t.Fatalf("log.Close() error = %v", err)
		}

		if _, err := s.AppendMessage(&transport.Message{Role: transport.RoleUser, Text: "lost"}, MessageMeta{}); err == nil {
			t.Fatal("AppendMessage() error = nil, want write error")
		}
		if got, want := s.Transcript(), transcriptOf("hi", "hello"); !reflect.DeepEqual(got, want) {
			t.Fatalf("transcript = %+v, want %+v", got, want)
		}
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		reopened, err := OpenStore(root, id, testOptions())
		if err != nil {
			t.Fatalf("OpenStore() error = %v", err)
		}
		t.Cleanup(func() { _ = reopened.Close() })
		if got, want := reopened.Transcript(), transcriptOf("hi", "hello"); !reflect.DeepEqual(got, want) {
			t.Fatalf("reopened transcript = %+v, want %+v", got, want)
		}
	})

	t.Run("should_keep_abandoned_branch_when_compacted_and_reopened", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		mustAppend(t, s, "one", "two")
		mustAppend(t, s, "old", "branch")
		target := s.Entries()[1].ID
		if err := s.Rewind(target); err != nil {
			t.Fatalf("Rewind() error = %v", err)
		}
		mustAppend(t, s, "new", "branch")
		if err := s.Compact(); err != nil {
			t.Fatalf("Compact() error = %v", err)
		}
		id := s.ID()
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}

		reopened, err := OpenStore(root, id, testOptions())
		if err != nil {
			t.Fatalf("OpenStore() error = %v", err)
		}
		t.Cleanup(func() { _ = reopened.Close() })
		oldTarget := ""
		for _, e := range reopened.Entries() {
			if e.Kind == KindMessage && e.Message != nil && e.Message.Role == transport.RoleAssistant && e.Message.Text == "branch" && e.Seq == 4 {
				oldTarget = e.ID
			}
		}
		if oldTarget == "" {
			t.Fatal("abandoned branch entry missing after compaction")
		}
		if err := reopened.Rewind(oldTarget); err != nil {
			t.Fatalf("Rewind(old) error = %v", err)
		}
		want := []transport.Message{
			{Role: transport.RoleUser, Text: "one"},
			{Role: transport.RoleAssistant, Text: "two"},
			{Role: transport.RoleUser, Text: "old"},
			{Role: transport.RoleAssistant, Text: "branch"},
		}
		if got := reopened.Transcript(); !reflect.DeepEqual(got, want) {
			t.Fatalf("transcript = %+v, want %+v", got, want)
		}
	})

	t.Run("should_ignore_stale_generation_log_when_reopened", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		mustAppend(t, s, "hi", "hello")
		if err := s.Compact(); err != nil {
			t.Fatalf("Compact() error = %v", err)
		}
		id := s.ID()
		stale := filepath.Join(filepath.Dir(s.Path()), id+".g0.log")
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		garbage := `{"id":"stale","seq":99,"kind":"message","message":{"role":"user","text":"stale"},"time":"2026-01-02T03:04:05Z"}` + "\n"
		if err := os.WriteFile(stale, []byte(garbage), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}

		reopened, err := OpenStore(root, id, testOptions())
		if err != nil {
			t.Fatalf("OpenStore() error = %v", err)
		}
		t.Cleanup(func() { _ = reopened.Close() })
		if got, want := reopened.Transcript(), transcriptOf("hi", "hello"); !reflect.DeepEqual(got, want) {
			t.Fatalf("transcript = %+v, want %+v", got, want)
		}
	})
}
