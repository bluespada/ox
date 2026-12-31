package sessions

import (
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestStoreShouldCommitNoticeImmediatelyWhenAppended(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	if _, err := store.AppendNotice(NoticeWarn, "aborted"); err != nil {
		t.Fatalf("AppendNotice() error = %v", err)
	}

	entries := store.Entries()
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if entries[0].Type != KindNotice || entries[0].Level != NoticeWarn || entries[0].Text != "aborted" {
		t.Fatalf("entry = %+v, want notice warn aborted", entries[0])
	}
}

func TestStoreShouldKeepNoticeAfterDiscardTurnWhenTurnAbandoned(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	if _, err := store.AppendNotice(NoticeWarn, "aborted"); err != nil {
		t.Fatalf("AppendNotice() error = %v", err)
	}

	if entries := store.Entries(); len(entries) != 1 {
		t.Fatalf("entries = %+v, want the committed notice kept", entries)
	}
}

func TestStoreShouldKeepNoticeOutOfModelTranscript(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	if _, err := store.AppendMessage(ptrMessage(userMessage("hi")), &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	if _, err := store.AppendNotice(NoticeWarn, "aborted"); err != nil {
		t.Fatalf("AppendNotice() error = %v", err)
	}

	want := []protocol.Message{userMessage("hi")}
	if got := store.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Transcript() = %+v, want only the user message", got)
	}
}
