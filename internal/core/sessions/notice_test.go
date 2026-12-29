package sessions

import (
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestStoreShouldCommitStagedNoticeAsANoticeEntry(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	if _, err := store.StageNotice(NoticeWarn, "aborted"); err != nil {
		t.Fatalf("StageNotice() error = %v", err)
	}
	if got := len(store.Entries()); got != 0 {
		t.Fatalf("entries before commit = %d, want 0", got)
	}
	if err := store.CommitTurn(); err != nil {
		t.Fatalf("CommitTurn() error = %v", err)
	}

	entries := store.Entries()
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if entries[0].Type != KindNotice || entries[0].Level != NoticeWarn || entries[0].Text != "aborted" {
		t.Fatalf("entry = %+v, want notice warn aborted", entries[0])
	}
}

func TestStoreShouldDiscardStagedNoticeWithTheTurn(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	if _, err := store.StageNotice(NoticeWarn, "aborted"); err != nil {
		t.Fatalf("StageNotice() error = %v", err)
	}
	if err := store.DiscardTurn(); err != nil {
		t.Fatalf("DiscardTurn() error = %v", err)
	}

	if entries := store.Entries(); len(entries) != 0 {
		t.Fatalf("entries = %+v, want none after discard", entries)
	}
}

func TestStoreShouldExposeAStagedNoticeInLiveEntries(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	if _, err := store.StageNotice(NoticeError, "boom"); err != nil {
		t.Fatalf("StageNotice() error = %v", err)
	}

	live := store.LiveEntries()
	if len(live) != 1 || live[0].Type != KindNotice || live[0].Level != NoticeError || live[0].Text != "boom" {
		t.Fatalf("LiveEntries() = %+v, want the staged notice error boom", live)
	}
}

func TestStoreShouldKeepNoticesOutOfTheModelTranscript(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	if _, err := store.StageMessage(ptrMessage(userMessage("hi")), &MessageMeta{}); err != nil {
		t.Fatalf("StageMessage() error = %v", err)
	}
	if _, err := store.StageNotice(NoticeWarn, "aborted"); err != nil {
		t.Fatalf("StageNotice() error = %v", err)
	}
	if err := store.CommitTurn(); err != nil {
		t.Fatalf("CommitTurn() error = %v", err)
	}

	want := []protocol.Message{userMessage("hi")}
	if got := store.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Transcript() = %+v, want only the user message", got)
	}
}
