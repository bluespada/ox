package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/tui/registry"
	"github.com/bluespada/ox/internal/tui/state"
)

func newTestApp(t *testing.T, opts Options) *App {
	t.Helper()
	app, err := New(opts)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return app
}

func renderScreen(t *testing.T, app *App, width, height int) *rentest.Handle {
	t.Helper()
	provider, err := app.Screen()
	if err != nil {
		t.Fatalf("Screen() error = %v", err)
	}
	h := rentest.Render(t, provider, rentest.Size{Width: width, Height: height})
	t.Cleanup(h.Close)
	return h
}

func TestAppSubmitsPromptOnEnter(t *testing.T) {
	app := newTestApp(t, Options{})
	store := app.Store
	h := renderScreen(t, app, 60, 12)

	h.Type("hello")
	h.Key(ranch.KeyEnter)

	if !h.WaitText("echo: hello") {
		t.Fatalf("screen = %q, want echoed prompt", h.Text())
	}
	if got := store.Get().Draft; got != "" {
		t.Fatalf("draft = %q, want empty after submit", got)
	}
	if store.Get().Status.Busy {
		t.Fatal("busy = true, want false after finished turn")
	}
}

func TestAppForwardsEveryEnterSubmitWhileBusy(t *testing.T) {
	app := newTestApp(t, Options{})
	store := app.Store
	prompts := make(chan string, 2)
	app.OnSubmit = func(prompt string) {
		state.Submit(store, prompt)
		prompts <- prompt
	}
	h := renderScreen(t, app, 60, 12)

	h.Type("first")
	h.Key(ranch.KeyEnter)
	if got := <-prompts; got != "first" {
		t.Fatalf("first submit = %q, want first", got)
	}
	if !h.WaitText("Working...") {
		t.Fatalf("screen = %q, want the loading indicator", h.Text())
	}

	h.Type("second")
	h.Key(ranch.KeyEnter)
	if got := <-prompts; got != "second" {
		t.Fatalf("second submit = %q, want second while busy", got)
	}
	state.FinishTurn(store, "")
}

func TestQueueWidgetRendersWhenNonEmptyAndHidesWhenEmpty(t *testing.T) {
	app := newTestApp(t, Options{})
	store := app.Store
	h := renderScreen(t, app, 60, 16)

	if strings.Contains(h.Text(), "⏎") {
		t.Fatalf("screen = %q, want no queue rows while the queue is empty", h.Text())
	}
	state.Enqueue(store, "queued text", "steer")
	if !h.WaitText("queued text") || !strings.Contains(h.Text(), "⏎ queued text") {
		t.Fatalf("screen = %q, want the queued row with its steer tag", h.Text())
	}
	state.ClearQueue(store)
	if !h.WaitFor(func() bool { return !strings.Contains(h.Text(), "queued text") }) {
		t.Fatalf("screen = %q, want the queue row removed after clear", h.Text())
	}
}

func TestTranscriptRendersStreamedReply(t *testing.T) {
	app := newTestApp(t, Options{})
	store := app.Store
	app.OnSubmit = func(string) {
		state.AssistantDelta(store, "streamed ")
		state.AssistantDelta(store, "answer")
		state.FinishTurn(store, "")
	}
	h := renderScreen(t, app, 60, 12)

	h.Type("hi")
	h.Key(ranch.KeyEnter)

	if !h.WaitText("streamed answer") {
		t.Fatalf("screen = %q, want the streamed answer", h.Text())
	}
	if !strings.Contains(h.Text(), "hi") {
		t.Fatalf("screen = %q, want the user prompt", h.Text())
	}
}

// headerComponent is a native component registered in a test slot.
type headerComponent struct {
	text  string
	onKey func()
}

func (c *headerComponent) Render() ranch.Element {
	return ranch.Text{Child: c.text}
}

func (c *headerComponent) OnKey(ranch.Key) bool {
	c.onKey()
	return true
}

func TestRegistryRendersRegisteredNativeComponent(t *testing.T) {
	app := newTestApp(t, Options{})
	keys := 0
	err := app.Components.Register(registry.Entry{
		Name: "test.widget",
		Slot: registry.SlotWidget,
		Build: func(registry.Deps) ranch.Component {
			return &headerComponent{text: "custom header", onKey: func() { keys++ }}
		},
	})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	// The shell builds on the first frame, so an entry registered after the
	// app is constructed still appears.
	h := renderScreen(t, app, 60, 12)

	if !strings.Contains(h.Text(), "custom header") {
		t.Fatalf("screen = %q, want the registered header", h.Text())
	}
	h.Press(ranch.Key{Code: ranch.KeyG, Mods: ranch.ModCtrl})
	if keys == 0 {
		t.Fatal("registered component OnKey was not called")
	}
}

func TestRegistryRejectsInvalidEntries(t *testing.T) {
	r := registry.New()
	build := func(registry.Deps) ranch.Component { return &headerComponent{text: "x", onKey: func() {}} }
	if err := r.Register(registry.Entry{Name: "", Slot: registry.SlotWidget, Build: build}); !errors.Is(err, registry.ErrInvalidEntry) {
		t.Fatalf("empty name error = %v, want ErrInvalidEntry", err)
	}
	if err := r.Register(registry.Entry{Name: "a", Slot: "nope", Build: build}); !errors.Is(err, registry.ErrInvalidEntry) {
		t.Fatalf("bad slot error = %v, want ErrInvalidEntry", err)
	}
	if err := r.Register(registry.Entry{Name: "a", Slot: registry.SlotWidget}); !errors.Is(err, registry.ErrInvalidEntry) {
		t.Fatalf("nil build error = %v, want ErrInvalidEntry", err)
	}
	entry := registry.Entry{Name: "a", Slot: registry.SlotWidget, Build: build}
	if err := r.Register(entry); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if err := r.Register(entry); !errors.Is(err, registry.ErrDuplicateName) {
		t.Fatalf("duplicate error = %v, want ErrDuplicateName", err)
	}
}

func TestRegistryOrdersByOrderThenName(t *testing.T) {
	r := registry.New()
	build := func(registry.Deps) ranch.Component { return &headerComponent{onKey: func() {}} }
	for _, entry := range []registry.Entry{
		{Name: "b", Slot: registry.SlotTranscript, Order: 1, Build: build},
		{Name: "a", Slot: registry.SlotTranscript, Order: 1, Build: build},
		{Name: "c", Slot: registry.SlotTranscript, Order: 0, Build: build},
	} {
		if err := r.Register(entry); err != nil {
			t.Fatalf("Register(%q) error = %v", entry.Name, err)
		}
	}
	entries := r.Entries(registry.SlotTranscript)
	got := []string{entries[0].Name, entries[1].Name, entries[2].Name}
	want := []string{"c", "a", "b"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

func TestCtrlCClearsDraftThenQuitsWhenIdle(t *testing.T) {
	app := newTestApp(t, Options{})
	store := app.Store
	quits := 0
	app.quit = func() { quits++ }
	h := renderScreen(t, app, 60, 12)

	h.Type("draft text")
	h.Press(ranch.Key{Code: ranch.KeyC, Mods: ranch.ModCtrl})
	if got := store.Get().Draft; got != "" {
		t.Fatalf("draft = %q, want cleared", got)
	}
	if quits != 0 {
		t.Fatalf("quits = %d, want none after the first ctrl+c", quits)
	}

	h.Press(ranch.Key{Code: ranch.KeyC, Mods: ranch.ModCtrl})
	if quits != 1 {
		t.Fatalf("quits = %d, want one after ctrl+c on an empty, idle composer", quits)
	}
}

func TestCtrlCClearsDraftThenCancelsBusyTurn(t *testing.T) {
	app := newTestApp(t, Options{})
	store := app.Store
	quits := 0
	cancels := 0
	app.quit = func() { quits++ }
	app.OnCancel = func() { cancels++ }
	prompts := make(chan string, 1)
	app.OnSubmit = func(prompt string) {
		state.Submit(store, prompt)
		prompts <- prompt
	}
	h := renderScreen(t, app, 60, 12)

	h.Type("hello")
	h.Key(ranch.KeyEnter)
	<-prompts
	if !h.WaitText("Working...") {
		t.Fatalf("screen = %q, want the loading indicator", h.Text())
	}

	h.Type("next")
	h.Press(ranch.Key{Code: ranch.KeyC, Mods: ranch.ModCtrl})
	if got := store.Get().Draft; got != "" {
		t.Fatalf("draft = %q, want cleared while busy", got)
	}
	h.Press(ranch.Key{Code: ranch.KeyC, Mods: ranch.ModCtrl})
	if cancels != 1 {
		t.Fatalf("cancels = %d, want one after ctrl+c on an empty, busy composer", cancels)
	}
	if quits != 0 {
		t.Fatalf("quits = %d, want none while a turn was busy", quits)
	}
	state.FinishTurn(store, "")
}
