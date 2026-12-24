package sessions

import (
	"errors"
	"testing"
)

// Settings are persisted in the session meta doc, which a resume reads back.
// The mutants below change each branch of SetSessionSettings and the meta
// load and confirm the tests observe the change.

func TestShouldKeepOneSettingWhenOnlyTheOtherIsSet(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.SetSessionSettings("acme/fast", "high"); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	if err := store.SetSessionSettings("", "low"); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	if got := store.Model(); got != "" {
		t.Errorf("Model() = %q, want cleared", got)
	}
	if got := store.Effort(); got != "low" {
		t.Errorf("Effort() = %q, want low", got)
	}
}

func TestShouldKeepEffortWhenModelCleared(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.SetSessionSettings("acme/fast", "high"); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	if err := store.SetSessionSettings("acme/slow", ""); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	if got := store.Model(); got != "acme/slow" {
		t.Errorf("Model() = %q, want acme/slow", got)
	}
	if got := store.Effort(); got != "" {
		t.Errorf("Effort() = %q, want cleared", got)
	}
}

func TestShouldReportReadOnlyBeforeTouchingMetaWhenStoreReadOnly(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	readOnly, err := OpenStore(root, id, StoreOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenStore(ReadOnly) error = %v", err)
	}
	defer func() { _ = readOnly.Close() }()

	err = readOnly.SetSessionSettings("acme/fast", "high")
	if !errors.Is(err, ErrReadOnly) {
		t.Fatalf("SetSessionSettings() error = %v, want ErrReadOnly", err)
	}
	if got := readOnly.Model(); got != "" {
		t.Errorf("Model() = %q, want unchanged after refusal", got)
	}
}

func TestShouldReportSettingsOnListedSummaryWhenSaved(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.SetSessionSettings("acme/fast", "max"); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	summaries, err := List(root)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(summaries) != 1 || summaries[0].Model != "acme/fast" || summaries[0].Effort != "max" {
		t.Fatalf("summaries = %+v, want model acme/fast effort max", summaries)
	}
}
