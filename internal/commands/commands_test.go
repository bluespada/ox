package commands

import (
	"errors"
	"strings"
	"testing"
)

type fakeHost struct {
	busy       bool
	notes      []string
	cleared    bool
	quits      int
	resets     int
	newErr     error
	resumeErr  error
	resumed    []string
	picker     int
	rows       []SessionRow
	models     []string
	model      string
	modelErr   error
	efforts    []string
	effort     string
	effortErr  error
	setModels  []string
	setEfforts []string
}

func (h *fakeHost) Busy() bool        { return h.busy }
func (h *fakeHost) ResetDraft()       { h.resets++ }
func (h *fakeHost) ClearTranscript()  { h.cleared = true }
func (h *fakeHost) Note(text string)  { h.notes = append(h.notes, text) }
func (h *fakeHost) Quit()             { h.quits++ }
func (h *fakeHost) NewSession() error { return h.newErr }
func (h *fakeHost) ResumeSession(id string) error {
	h.resumed = append(h.resumed, id)
	return h.resumeErr
}
func (h *fakeHost) Sessions(string) []SessionRow { return h.rows }
func (h *fakeHost) OpenSessionPicker()           { h.picker++ }
func (h *fakeHost) Models() []string             { return h.models }
func (h *fakeHost) Model() string                { return h.model }
func (h *fakeHost) SetModel(ref string) error {
	h.setModels = append(h.setModels, ref)
	if h.modelErr != nil {
		return h.modelErr
	}
	h.model = ref
	return nil
}
func (h *fakeHost) Efforts() []string { return h.efforts }
func (h *fakeHost) Effort() string    { return h.effort }
func (h *fakeHost) SetEffort(level string) error {
	h.setEfforts = append(h.setEfforts, level)
	if h.effortErr != nil {
		return h.effortErr
	}
	h.effort = level
	return nil
}

func TestShouldRejectInvalidCommands(t *testing.T) {
	r := New()
	if err := r.Register(Command{}); err == nil {
		t.Fatal("Register(empty) error = nil, want an error")
	}
	cmd := Command{Name: "a", Run: func(*Registry, Host, string) {}}
	if err := r.Register(cmd); err != nil {
		t.Fatalf("Register(a) error = %v", err)
	}
	if err := r.Register(cmd); err == nil {
		t.Fatal("Register(duplicate) error = nil, want an error")
	}
}

func TestShouldOfferEveryCommandInTheCompletionList(t *testing.T) {
	r := Builtin()
	offered := r.Completions()
	for _, cmd := range r.List() {
		found := false
		for _, item := range offered {
			if item.Value == cmd.Name {
				found = true
			}
		}
		if !found {
			t.Fatalf("offered = %+v, want command %q completable", offered, cmd.Name)
		}
	}
}

func TestShouldDispatchBuiltinCommands(t *testing.T) {
	r := Builtin()
	h := &fakeHost{}
	if !r.Dispatch("/help", h) || len(h.notes) != 1 {
		t.Fatalf("help dispatch = notes %+v, want one help note", h.notes)
	}
	for _, want := range []string{"/help", "/clear", "/quit"} {
		if !strings.Contains(h.notes[0], want) {
			t.Fatalf("help = %q, want it to list %s", h.notes[0], want)
		}
	}
	if !r.Dispatch("/clear", h) || !h.cleared {
		t.Fatal("clear dispatch did not clear the transcript")
	}
	h.busy = true
	if !r.Dispatch("/clear", h) || !strings.Contains(h.notes[len(h.notes)-1], "cannot clear") {
		t.Fatal("clear dispatch while busy did not refuse")
	}
	if !r.Dispatch("/quit", h) || h.quits != 1 {
		t.Fatalf("quits = %d, want 1", h.quits)
	}
	if r.Dispatch("/unknown", h) {
		t.Fatal("Dispatch(/unknown) = true, want false")
	}
}
func TestShouldStartNewSessionAndClearTranscript(t *testing.T) {
	r := Builtin()
	h := &fakeHost{}
	if !r.Dispatch("/new", h) || !h.cleared {
		t.Fatal("/new did not clear the transcript")
	}
	if len(h.notes) == 0 || !strings.Contains(h.notes[len(h.notes)-1], "new session") {
		t.Fatalf("notes = %+v, want a new session note", h.notes)
	}
	h.busy = true
	h.cleared = false
	if !r.Dispatch("/new", h) || h.cleared {
		t.Fatal("/new cleared the transcript while busy")
	}
}

func TestShouldOpenPickerWhenResumeHasNoArguments(t *testing.T) {
	r := Builtin()
	h := &fakeHost{}
	if !r.Dispatch("/resume", h) || h.picker != 1 {
		t.Fatalf("picker = %d, want 1", h.picker)
	}
}

func TestShouldResumeNamedSessionWhenResumeHasArgument(t *testing.T) {
	r := Builtin()
	h := &fakeHost{}
	if !r.Dispatch("/resume abc123", h) || len(h.resumed) != 1 || h.resumed[0] != "abc123" {
		t.Fatalf("resumed = %+v, want abc123", h.resumed)
	}
	h.resumeErr = errors.New("not found")
	_ = r.Dispatch("/resume missing", h)
	if got := h.notes[len(h.notes)-1]; !strings.Contains(got, "could not resume") {
		t.Fatalf("note = %q, want a resume failure note", got)
	}
	h.busy = true
	_ = r.Dispatch("/resume abc123", h)
	if len(h.resumed) != 2 {
		t.Fatalf("resumed = %+v, want no resume while busy", h.resumed)
	}
}
