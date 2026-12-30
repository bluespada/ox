package sessions

import (
	"errors"
	"strings"
	"testing"
)

func TestShouldDeriveTitleFromFirstPromptLineWithinLimits(t *testing.T) {
	cases := []struct {
		prompt string
		want   string
	}{
		{"fix the parser", "fix the parser"},
		{"\n\n  fix   the\tparser \nsecond line", "fix the parser"},
		{"one two three four five six seven eight nine", "one two three four five six seven eight"},
		{"", ""},
		{"   \n\t ", ""},
	}
	for _, tc := range cases {
		if got := TitleFromPrompt(tc.prompt); got != tc.want {
			t.Errorf("TitleFromPrompt(%q) = %q, want %q", tc.prompt, got, tc.want)
		}
	}
	long := strings.Repeat("a", 200)
	if got := TitleFromPrompt(long); len(got) > titleMaxBytes {
		t.Errorf("TitleFromPrompt(long) = %d bytes, want at most %d", len(got), titleMaxBytes)
	}
	multi := TitleFromPrompt(strings.Repeat("é", 200))
	if !strings.HasPrefix(strings.Repeat("é", 200), multi) || len(multi) > titleMaxBytes {
		t.Errorf("TitleFromPrompt(utf8) = %q, want a valid prefix", multi)
	}
}

func TestShouldStoreFirstPromptAsTitleWhenSessionCommitsUserMessage(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	for _, text := range []string{"fix the parser", "second prompt"} {
		message := userMessage(text)
		if _, err := store.AppendMessage(&message, &MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage(%q) error = %v", text, err)
		}
	}
	if got := store.Title(); got != "fix the parser" {
		t.Errorf("Title() = %q, want the first prompt", got)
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
	if got := reopened.Title(); got != "fix the parser" {
		t.Errorf("reopened Title() = %q, want the persisted title", got)
	}
	summaries, err := List(root)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(summaries) != 1 || summaries[0].Title != "fix the parser" {
		t.Fatalf("List() = %+v, want the title", summaries)
	}
}

func TestShouldDeriveTitleFromFirstPromptWhenSessionPredatesTitles(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	message := userMessage("old session")
	if _, err := store.AppendMessage(&message, &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	err = store.session.Commit(t.Context(), func(tx *Tx) error {
		doc, err := tx.SessionDoc(sessionMetaDefinition, "", nil)
		if err != nil {
			return err
		}
		delete(doc.Value, "title")
		return nil
	})
	if err != nil {
		t.Fatalf("commit error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	summaries, err := List(root)
	if err != nil || len(summaries) != 1 {
		t.Fatalf("List() = %+v, %v", summaries, err)
	}
	if got := summaries[0].Title; got != "old session" {
		t.Errorf("Summary.Title = %q, want the first prompt derived", got)
	}
}

func TestShouldStoreTitleWhenStagedTurnCommits(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	message := userMessage("staged\nsecond line")
	if _, err := store.StageMessage(&message, &MessageMeta{}); err != nil {
		t.Fatalf("StageMessage() error = %v", err)
	}
	if got := store.Title(); got != "" {
		t.Errorf("Title() before commit = %q, want empty", got)
	}
	if err := store.CommitTurn(); err != nil {
		t.Fatalf("CommitTurn() error = %v", err)
	}
	if got := store.Title(); got != "staged" {
		t.Errorf("Title() = %q, want the staged prompt", got)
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
	if got := reopened.Title(); got != "staged" {
		t.Errorf("reopened Title() = %q, want the persisted title", got)
	}
}

func TestShouldTakeTitleFromFirstPromptWithTextWhenEarlierPromptIsEmpty(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	for _, text := range []string{"   ", "first real prompt", "later prompt"} {
		message := userMessage(text)
		if _, err := store.AppendMessage(&message, &MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage(%q) error = %v", text, err)
		}
	}
	if got := store.Title(); got != "first real prompt" {
		t.Errorf("Title() = %q, want the first prompt with text", got)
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
	if got := reopened.Title(); got != "first real prompt" {
		t.Errorf("reopened Title() = %q, want the persisted title", got)
	}
}

func TestShouldKeepClearedTitleWhenSetTitleCalledWithEmpty(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	first := userMessage("first prompt")
	if _, err := store.AppendMessage(&first, &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	if err := store.SetTitle("  "); err != nil {
		t.Fatalf("SetTitle() error = %v", err)
	}
	second := userMessage("second prompt")
	if _, err := store.AppendMessage(&second, &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	if got := store.Title(); got != "" {
		t.Errorf("Title() = %q, want the cleared title kept", got)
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
	if got := reopened.Title(); got != "" {
		t.Errorf("reopened Title() = %q, want the cleared title kept", got)
	}
	summaries, err := List(root)
	if err != nil || len(summaries) != 1 {
		t.Fatalf("List() = %+v, %v", summaries, err)
	}
	if got := summaries[0].Title; got != "" {
		t.Errorf("Summary.Title = %q, want the cleared title, not the first prompt", got)
	}
}

func TestShouldReplaceTitleWhenSetTitleCalledAndRefuseReadOnly(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.SetTitle("  generated   title "); err != nil {
		t.Fatalf("SetTitle() error = %v", err)
	}
	if got := store.Title(); got != "generated title" {
		t.Errorf("Title() = %q, want the normalized title", got)
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	readOnly, err := OpenStore(root, id, StoreOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = readOnly.Close() }()
	if err := readOnly.SetTitle("other"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("SetTitle() error = %v, want ErrReadOnly", err)
	}
	if got := readOnly.Title(); got != "generated title" {
		t.Errorf("read-only Title() = %q, want the persisted title", got)
	}
}

func TestShouldCarryTitleToForkWhenForked(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	message := userMessage("fork me")
	entry, err := store.AppendMessage(&message, &MessageMeta{})
	if err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	fork, err := store.Fork(entry.ID)
	if err != nil {
		t.Fatalf("Fork() error = %v", err)
	}
	defer func() { _ = fork.Close() }()
	if got := fork.Title(); got != "fork me" {
		t.Errorf("fork Title() = %q, want the source title", got)
	}
}

func TestShouldKeepClearedTitleOnForkWhenSourceTitleIsEmpty(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	message := userMessage("fork me")
	entry, err := store.AppendMessage(&message, &MessageMeta{})
	if err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	if err := store.SetTitle(""); err != nil {
		t.Fatalf("SetTitle() error = %v", err)
	}
	fork, err := store.Fork(entry.ID)
	if err != nil {
		t.Fatalf("Fork() error = %v", err)
	}
	defer func() { _ = fork.Close() }()
	if got := fork.Title(); got != "" {
		t.Errorf("fork Title() = %q, want the cleared title kept", got)
	}
	next := userMessage("next prompt")
	if _, err := fork.AppendMessage(&next, &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	if got := fork.Title(); got != "" {
		t.Errorf("fork Title() after prompt = %q, want the cleared title kept", got)
	}
	summaries, err := List(root)
	if err != nil || len(summaries) != 2 {
		t.Fatalf("List() = %+v, %v", summaries, err)
	}
	for _, summary := range summaries {
		if summary.Title != "" {
			t.Errorf("Summary %s Title = %q, want the cleared title kept", summary.ID, summary.Title)
		}
	}
}
