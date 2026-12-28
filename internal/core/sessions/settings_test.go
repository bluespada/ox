package sessions

import (
	"errors"
	"testing"
)

func TestShouldPersistModelAndEffortWhenSetSessionSettingsCalled(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.SetSessionSettings("acme/fast", "high"); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reopened, err := OpenStore(root, id, testOptions())
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	if got := reopened.Model(); got != "acme/fast" {
		t.Errorf("Model() = %q, want acme/fast", got)
	}
	if got := reopened.Effort(); got != "high" {
		t.Errorf("Effort() = %q, want high", got)
	}
}

func TestShouldReportSavedSettingsOnTheStoreWhenSetSessionSettingsCalled(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.SetSessionSettings("acme/fast", "low"); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	if got := store.Model(); got != "acme/fast" {
		t.Errorf("Model() = %q, want acme/fast", got)
	}
	if got := store.Effort(); got != "low" {
		t.Errorf("Effort() = %q, want low", got)
	}
}

func TestShouldClearSettingsWhenSetSessionSettingsCalledWithEmptyValues(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.SetSessionSettings("acme/fast", "high"); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	if err := store.SetSessionSettings("", ""); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reopened, err := OpenStore(root, id, testOptions())
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	if got := reopened.Model(); got != "" {
		t.Errorf("Model() = %q, want cleared", got)
	}
	if got := reopened.Effort(); got != "" {
		t.Errorf("Effort() = %q, want cleared", got)
	}
}

func TestShouldTrimWhitespaceWhenSetSessionSettingsTrims(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.SetSessionSettings("  acme/fast ", " high  "); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	if got := store.Model(); got != "acme/fast" {
		t.Errorf("Model() = %q, want acme/fast", got)
	}
	if got := store.Effort(); got != "high" {
		t.Errorf("Effort() = %q, want high", got)
	}
}

func TestShouldOpenEmptySettingsWhenSessionPredatesThem(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reopened, err := OpenStore(root, id, testOptions())
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	if got := reopened.Model(); got != "" {
		t.Errorf("Model() = %q, want empty for a session that never set one", got)
	}
	if got := reopened.Effort(); got != "" {
		t.Errorf("Effort() = %q, want empty for a session that never set one", got)
	}
}

func TestShouldRefuseAndLeaveSettingsUnchangedWhenStoreIsReadOnly(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.SetSessionSettings("acme/fast", "high"); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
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

	err = readOnly.SetSessionSettings("other/model", "low")
	if !errors.Is(err, ErrReadOnly) {
		t.Fatalf("SetSessionSettings() error = %v, want ErrReadOnly", err)
	}
	if got := readOnly.Model(); got != "acme/fast" {
		t.Errorf("Model() = %q, want the persisted acme/fast", got)
	}
	if got := readOnly.Effort(); got != "high" {
		t.Errorf("Effort() = %q, want the persisted high", got)
	}
}

func TestShouldReportSavedSettingsInTheSummaryWhenListed(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.SetSessionSettings("acme/fast", "high"); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	summaries, err := List(root)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("List() = %d summaries, want 1", len(summaries))
	}
	if summaries[0].Model != "acme/fast" || summaries[0].Effort != "high" {
		t.Errorf("summary settings = %q/%q, want acme/fast/high", summaries[0].Model, summaries[0].Effort)
	}
}

func TestShouldCarrySettingsToForkWhenForked(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	user := userMessage("hi")
	entry, err := store.AppendMessage(&user, &MessageMeta{})
	if err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	if err := store.SetSessionSettings("acme/fast", "high"); err != nil {
		t.Fatalf("SetSessionSettings() error = %v", err)
	}

	fork, err := store.Fork(entry.ID)
	if err != nil {
		t.Fatalf("Fork() error = %v", err)
	}
	defer func() { _ = fork.Close() }()
	if got := fork.Model(); got != "acme/fast" {
		t.Errorf("fork Model() = %q, want acme/fast", got)
	}
	if got := fork.Effort(); got != "high" {
		t.Errorf("fork Effort() = %q, want high", got)
	}
}
