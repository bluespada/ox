package sessions

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/schema/transport"
)

type fixedReader struct {
	next byte
}

func (r *fixedReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = r.next
		r.next++
	}
	return len(p), nil
}

func testOptions() StoreOptions {
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	return StoreOptions{
		Clock: func() time.Time { return fixed },
		Rand:  &fixedReader{},
	}
}

func mustCreateStore(t *testing.T, root, cwd string) *Store {
	t.Helper()
	s, err := CreateStore(root, cwd, testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func mustAppendMessage(t *testing.T, s *Store, msg *transport.Message, meta MessageMeta) Entry {
	t.Helper()
	entry, err := s.AppendMessage(msg, meta)
	if err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	return entry
}

func mustAppend(t *testing.T, s *Store, user, assistant string) {
	t.Helper()
	userMsg := transport.Message{Role: transport.RoleUser, Text: user}
	assistantMsg := transport.Message{Role: transport.RoleAssistant, Text: assistant}
	mustAppendMessage(t, s, &userMsg, MessageMeta{})
	mustAppendMessage(t, s, &assistantMsg, MessageMeta{})
}

func transcriptOf(user, assistant string) []transport.Message {
	return []transport.Message{
		{Role: transport.RoleUser, Text: user},
		{Role: transport.RoleAssistant, Text: assistant},
	}
}

func toolConversation() []transport.Message {
	return []transport.Message{
		{Role: transport.RoleUser, Text: "run"},
		{
			Role:               transport.RoleAssistant,
			Reasoning:          "plan",
			ReasoningSignature: "sig",
			ToolCalls: []transport.ToolCall{{
				ID:        "call_1",
				Name:      "codemode",
				Arguments: json.RawMessage(`{"code":"x"}`),
			}},
		},
		{Role: transport.RoleTool, ToolCallID: "call_1", ToolName: "codemode", Text: "done", IsError: false},
	}
}

func appendConversation(t *testing.T, s *Store, messages []transport.Message) {
	t.Helper()
	for i := range messages {
		mustAppendMessage(t, s, &messages[i], MessageMeta{})
	}
}

func TestWorkspaceSlug(t *testing.T) {
	t.Run("should_wrap_absolute_cwd_with_dashes", func(t *testing.T) {
		got, err := WorkspaceSlug("/home/user/proj")
		if err != nil {
			t.Fatalf("WorkspaceSlug() error = %v", err)
		}
		if got != "--home-user-proj--" {
			t.Fatalf("slug = %q, want %q", got, "--home-user-proj--")
		}
	})

	t.Run("should_replace_colons_when_path_has_them", func(t *testing.T) {
		got, err := WorkspaceSlug("/home/user/a:b")
		if err != nil {
			t.Fatalf("WorkspaceSlug() error = %v", err)
		}
		if got != "--home-user-a-b--" {
			t.Fatalf("slug = %q, want %q", got, "--home-user-a-b--")
		}
	})
}

func TestCreateStore(t *testing.T) {
	t.Run("should_write_snapshot_under_slug_directory", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")

		want := filepath.Join(root, "--work-proj--", s.ID()+".jsonc")
		if got := s.Path(); got != want {
			t.Fatalf("path = %q, want %q", got, want)
		}
		if _, err := os.Stat(want); err != nil {
			t.Fatalf("snapshot stat error = %v", err)
		}
	})

	t.Run("should_write_snapshot_for_custom_cwd", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/other")

		want := filepath.Join(root, "--work-other--", s.ID()+".jsonc")
		if got := s.Path(); got != want {
			t.Fatalf("path = %q, want %q", got, want)
		}
	})

	t.Run("should_start_with_empty_transcript", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")

		if got := s.Transcript(); len(got) != 0 {
			t.Fatalf("transcript = %+v, want empty", got)
		}
	})

	t.Run("should_return_locked_error_when_session_is_open", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")

		_, err := OpenStore(root, s.ID(), testOptions())
		if !errors.Is(err, ErrLocked) {
			t.Fatalf("OpenStore() error = %v, want ErrLocked", err)
		}
	})
}

func TestStoreAppend(t *testing.T) {
	t.Run("should_append_user_then_assistant_messages", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")

		mustAppend(t, s, "hi", "hello")
		if got, want := s.Transcript(), transcriptOf("hi", "hello"); !reflect.DeepEqual(got, want) {
			t.Fatalf("transcript = %+v, want %+v", got, want)
		}
	})

	t.Run("should_persist_transcript_when_reopened", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		mustAppend(t, s, "hi", "hello")
		id := s.ID()
		if err := s.Close(); err != nil {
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
	})

	t.Run("should_return_closed_error_when_store_is_closed", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}

		_, err := s.AppendMessage(&transport.Message{Role: transport.RoleUser, Text: "hi"}, MessageMeta{})
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("AppendMessage() error = %v, want ErrClosed", err)
		}
	})

	t.Run("should_persist_reasoning_and_tool_messages_when_reopened", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		want := toolConversation()
		appendConversation(t, s, want)
		id := s.ID()
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}

		reopened, err := OpenStore(root, id, testOptions())
		if err != nil {
			t.Fatalf("OpenStore() error = %v", err)
		}
		t.Cleanup(func() { _ = reopened.Close() })
		if got := reopened.Transcript(); !reflect.DeepEqual(got, want) {
			t.Fatalf("transcript = %+v, want %+v", got, want)
		}
	})

	t.Run("should_reject_tool_entry_without_call_identity", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")

		_, err := s.AppendMessage(&transport.Message{Role: transport.RoleTool, Text: "out"}, MessageMeta{})
		if !errors.Is(err, ErrCorrupt) {
			t.Fatalf("AppendMessage() error = %v, want ErrCorrupt", err)
		}
		if got := len(s.Transcript()); got != 0 {
			t.Fatalf("transcript len = %d, want 0", got)
		}
	})

	t.Run("should_reject_tool_call_without_id_or_name", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")
		msg := transport.Message{
			Role:      transport.RoleAssistant,
			ToolCalls: []transport.ToolCall{{ID: "call_1", Arguments: json.RawMessage(`{}`)}},
		}

		_, err := s.AppendMessage(&msg, MessageMeta{})
		if !errors.Is(err, ErrCorrupt) {
			t.Fatalf("AppendMessage() error = %v, want ErrCorrupt", err)
		}
	})

	t.Run("should_normalize_invalid_tool_arguments_when_appended", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		msg := transport.Message{
			Role: transport.RoleAssistant,
			ToolCalls: []transport.ToolCall{{
				ID:        "call_1",
				Name:      "codemode",
				Arguments: json.RawMessage(`{bad`),
			}},
		}
		mustAppendMessage(t, s, &msg, MessageMeta{})
		id := s.ID()
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}

		reopened, err := OpenStore(root, id, testOptions())
		if err != nil {
			t.Fatalf("OpenStore() error = %v", err)
		}
		t.Cleanup(func() { _ = reopened.Close() })
		got := reopened.Transcript()
		if len(got) != 1 || len(got[0].ToolCalls) != 1 {
			t.Fatalf("transcript = %+v, want one tool call", got)
		}
		call := got[0].ToolCalls[0]
		if string(call.Arguments) != `{}` || call.ArgumentsError != "invalid tool call arguments" {
			t.Fatalf("call = %+v, want {} with arguments error", call)
		}
	})
}

func TestStoreUsage(t *testing.T) {
	t.Run("should_persist_assistant_metadata_when_message_appended", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		reasoning := 2
		cacheWrite1h := 1
		wantUsage := transport.Usage{
			Input:        10,
			Output:       5,
			CacheRead:    3,
			CacheWrite:   1,
			CacheWrite1h: &cacheWrite1h,
			Reasoning:    &reasoning,
			TotalTokens:  19,
		}
		mustAppendMessage(t, s, &transport.Message{Role: transport.RoleUser, Text: "hi"}, MessageMeta{})
		mustAppendMessage(t, s, &transport.Message{Role: transport.RoleAssistant, Text: "hello"}, MessageMeta{
			Model:      "gpt-5",
			StopReason: transport.StopReasonStop,
			Error:      "",
			Usage:      &wantUsage,
		})
		id := s.ID()
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}

		reopened, err := OpenStore(root, id, testOptions())
		if err != nil {
			t.Fatalf("OpenStore() error = %v", err)
		}
		t.Cleanup(func() { _ = reopened.Close() })
		entries := reopened.Entries()
		if len(entries) != 2 {
			t.Fatalf("entries = %d, want 2", len(entries))
		}
		if entries[0].Usage != nil {
			t.Fatalf("user entry usage = %+v, want nil", entries[0].Usage)
		}
		if got := entries[1]; got.Model != "gpt-5" || got.StopReason != transport.StopReasonStop {
			t.Fatalf("assistant metadata = %q/%q, want gpt-5/stop", got.Model, got.StopReason)
		}
		if got := entries[1].Usage; got == nil || !reflect.DeepEqual(*got, wantUsage) {
			t.Fatalf("assistant usage = %+v, want %+v", got, wantUsage)
		}
	})

	t.Run("should_copy_entry_when_returned_entries_are_mutated", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")
		reasoning := 2
		msg := transport.Message{
			Role:      transport.RoleAssistant,
			ToolCalls: []transport.ToolCall{{ID: "call_1", Name: "codemode", Arguments: json.RawMessage(`{"code":"x"}`)}},
		}
		mustAppendMessage(t, s, &msg, MessageMeta{Usage: &transport.Usage{Input: 10, Reasoning: &reasoning}})

		entries := s.Entries()
		entries[0].Usage.Input = 999
		*entries[0].Usage.Reasoning = 999
		entries[0].Message.ToolCalls[0].Arguments[0] = '['
		again := s.Entries()
		got := again[0]
		if got.Usage.Input != 10 || *got.Usage.Reasoning != 2 {
			t.Fatalf("usage = %+v, want input 10 reasoning 2", got.Usage)
		}
		if string(got.Message.ToolCalls[0].Arguments) != `{"code":"x"}` {
			t.Fatalf("arguments = %s, want original", got.Message.ToolCalls[0].Arguments)
		}
	})
}

func TestStoreRewind(t *testing.T) {
	t.Run("should_truncate_transcript_to_target_when_rewound", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")
		mustAppend(t, s, "one", "two")
		mustAppend(t, s, "three", "four")
		entries := s.Entries()
		target := entries[1].ID

		if err := s.Rewind(target); err != nil {
			t.Fatalf("Rewind() error = %v", err)
		}
		if got, want := s.Transcript(), transcriptOf("one", "two"); !reflect.DeepEqual(got, want) {
			t.Fatalf("transcript = %+v, want %+v", got, want)
		}
	})

	t.Run("should_keep_abandoned_entries_when_new_branch_appends", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")
		mustAppend(t, s, "one", "two")
		mustAppend(t, s, "three", "four")
		target := s.Entries()[1].ID
		if err := s.Rewind(target); err != nil {
			t.Fatalf("Rewind() error = %v", err)
		}

		mustAppend(t, s, "alt", "branch")
		want := []transport.Message{
			{Role: transport.RoleUser, Text: "one"},
			{Role: transport.RoleAssistant, Text: "two"},
			{Role: transport.RoleUser, Text: "alt"},
			{Role: transport.RoleAssistant, Text: "branch"},
		}
		if got := s.Transcript(); !reflect.DeepEqual(got, want) {
			t.Fatalf("transcript = %+v, want %+v", got, want)
		}
		if got := len(s.Entries()); got != 7 {
			t.Fatalf("entries = %d, want 7", got)
		}
	})

	t.Run("should_persist_rewind_when_reopened", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		mustAppend(t, s, "one", "two")
		mustAppend(t, s, "three", "four")
		target := s.Entries()[1].ID
		if err := s.Rewind(target); err != nil {
			t.Fatalf("Rewind() error = %v", err)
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
		if got, want := reopened.Transcript(), transcriptOf("one", "two"); !reflect.DeepEqual(got, want) {
			t.Fatalf("transcript = %+v, want %+v", got, want)
		}
	})

	t.Run("should_rewind_to_tool_result_when_target_is_tool_message", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")
		want := toolConversation()
		appendConversation(t, s, want)
		entries := s.Entries()
		if err := s.Rewind(entries[2].ID); err != nil {
			t.Fatalf("Rewind() error = %v", err)
		}
		if got := s.Transcript(); !reflect.DeepEqual(got, want) {
			t.Fatalf("transcript = %+v, want %+v", got, want)
		}
	})

	t.Run("should_return_entry_not_found_when_target_is_missing", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")

		err := s.Rewind("missing")
		if !errors.Is(err, ErrEntryNotFound) {
			t.Fatalf("Rewind() error = %v, want ErrEntryNotFound", err)
		}
	})
}

func TestStoreFork(t *testing.T) {
	t.Run("should_create_new_session_with_parent_when_forked", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		mustAppend(t, s, "one", "two")
		mustAppend(t, s, "three", "four")
		target := s.Entries()[1].ID

		fork, err := s.Fork(target)
		if err != nil {
			t.Fatalf("Fork() error = %v", err)
		}
		t.Cleanup(func() { _ = fork.Close() })
		if fork.ID() == s.ID() {
			t.Fatalf("fork id = %q, want a new id", fork.ID())
		}
		wantParent := &Parent{SessionID: s.ID(), EntryID: target}
		if got, want := fork.Parent(), wantParent; !reflect.DeepEqual(got, want) {
			t.Fatalf("parent = %+v, want %+v", got, want)
		}
		if got, want := fork.Transcript(), transcriptOf("one", "two"); !reflect.DeepEqual(got, want) {
			t.Fatalf("fork transcript = %+v, want %+v", got, want)
		}
		if _, err := os.Stat(fork.Path()); err != nil {
			t.Fatalf("fork file stat error = %v", err)
		}
	})

	t.Run("should_leave_source_unchanged_when_fork_appends", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")
		mustAppend(t, s, "one", "two")
		fork, err := s.Fork(s.Entries()[1].ID)
		if err != nil {
			t.Fatalf("Fork() error = %v", err)
		}
		t.Cleanup(func() { _ = fork.Close() })
		mustAppend(t, fork, "forked", "branch")

		if got, want := s.Transcript(), transcriptOf("one", "two"); !reflect.DeepEqual(got, want) {
			t.Fatalf("source transcript = %+v, want %+v", got, want)
		}
	})

	t.Run("should_keep_tool_chain_when_forked_at_tool_result", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")
		conversation := toolConversation()
		appendConversation(t, s, conversation)
		target := s.Entries()[2].ID

		fork, err := s.Fork(target)
		if err != nil {
			t.Fatalf("Fork() error = %v", err)
		}
		t.Cleanup(func() { _ = fork.Close() })
		if got := fork.Transcript(); !reflect.DeepEqual(got, conversation) {
			t.Fatalf("fork transcript = %+v, want %+v", got, conversation)
		}
	})

	t.Run("should_return_entry_not_found_when_target_is_missing", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")

		_, err := s.Fork("missing")
		if !errors.Is(err, ErrEntryNotFound) {
			t.Fatalf("Fork() error = %v, want ErrEntryNotFound", err)
		}
	})
}

func TestStoreCompact(t *testing.T) {
	t.Run("should_increment_generation_when_compacted", func(t *testing.T) {
		s := mustCreateStore(t, t.TempDir(), "/work/proj")
		mustAppend(t, s, "hi", "hello")

		if err := s.Compact(); err != nil {
			t.Fatalf("Compact() error = %v", err)
		}
		if got := s.Generation(); got != 1 {
			t.Fatalf("generation = %d, want 1", got)
		}
	})

	t.Run("should_keep_transcript_when_reopened_after_compact", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		mustAppend(t, s, "hi", "hello")
		if err := s.Compact(); err != nil {
			t.Fatalf("Compact() error = %v", err)
		}
		mustAppend(t, s, "more", "after")
		id := s.ID()
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}

		reopened, err := OpenStore(root, id, testOptions())
		if err != nil {
			t.Fatalf("OpenStore() error = %v", err)
		}
		t.Cleanup(func() { _ = reopened.Close() })
		want := []transport.Message{
			{Role: transport.RoleUser, Text: "hi"},
			{Role: transport.RoleAssistant, Text: "hello"},
			{Role: transport.RoleUser, Text: "more"},
			{Role: transport.RoleAssistant, Text: "after"},
		}
		if got := reopened.Transcript(); !reflect.DeepEqual(got, want) {
			t.Fatalf("transcript = %+v, want %+v", got, want)
		}
	})
}

func TestOpenStore(t *testing.T) {
	t.Run("should_return_corrupt_error_when_snapshot_is_invalid", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		path := s.Path()
		id := s.ID()
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}

		_, err := OpenStore(root, id, testOptions())
		if !errors.Is(err, ErrCorrupt) {
			t.Fatalf("OpenStore() error = %v, want ErrCorrupt", err)
		}
	})

	t.Run("should_accept_jsonc_comments_in_snapshot", func(t *testing.T) {
		root := t.TempDir()
		s := mustCreateStore(t, root, "/work/proj")
		path := s.Path()
		id := s.ID()
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile() error = %v", err)
		}
		commented := strings.Replace(string(data), "{", "{ // session header\n", 1)
		if err := os.WriteFile(path, []byte(commented), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}

		reopened, err := OpenStore(root, id, testOptions())
		if err != nil {
			t.Fatalf("OpenStore() error = %v", err)
		}
		_ = reopened.Close()
	})
}
