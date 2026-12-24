package commands

import (
	"errors"
	"strings"
	"testing"
)

func TestShouldNoteModelListWithCurrentMarkedWhenModelHasNoArgs(t *testing.T) {
	r := Builtin()
	h := &fakeHost{models: []string{"acme/fast", "acme/slow"}, model: "acme/fast"}

	if !r.Dispatch("/model", h) {
		t.Fatal("Dispatch(/model) = false, want true")
	}
	want := "Models:\n* acme/fast\n  acme/slow"
	if len(h.notes) != 1 || h.notes[0] != want {
		t.Fatalf("notes = %q, want %q", h.notes, want)
	}
	if len(h.setModels) != 0 {
		t.Fatalf("setModels = %q, want no switch without an argument", h.setModels)
	}
}

func TestShouldSwitchModelWhenModelHasArgument(t *testing.T) {
	r := Builtin()
	h := &fakeHost{models: []string{"acme/fast"}, model: "acme/fast"}

	if !r.Dispatch("/model acme/slow", h) {
		t.Fatal("Dispatch(/model acme/slow) = false, want true")
	}
	if len(h.setModels) != 1 || h.setModels[0] != "acme/slow" {
		t.Fatalf("setModels = %q, want acme/slow", h.setModels)
	}
	if len(h.notes) != 1 || h.notes[0] != "model: acme/slow" {
		t.Fatalf("notes = %q, want model: acme/slow", h.notes)
	}
}

func TestShouldNoteSwitchFailureWhenSetModelErrors(t *testing.T) {
	r := Builtin()
	h := &fakeHost{modelErr: errors.New("bad ref")}

	_ = r.Dispatch("/model nope", h)

	if len(h.notes) != 1 || !strings.Contains(h.notes[0], "could not switch model: bad ref") {
		t.Fatalf("notes = %q, want the switch failure noted", h.notes)
	}
}

func TestShouldRefuseModelSwitchWhenTurnBusy(t *testing.T) {
	r := Builtin()
	h := &fakeHost{busy: true, models: []string{"acme/fast"}}

	_ = r.Dispatch("/model acme/slow", h)

	if len(h.setModels) != 0 {
		t.Fatalf("setModels = %q, want no switch while busy", h.setModels)
	}
	if len(h.notes) != 1 || !strings.Contains(h.notes[0], "cannot switch model") {
		t.Fatalf("notes = %q, want a busy refusal", h.notes)
	}
}

func TestShouldNoteEffortListWithCurrentMarkedWhenEffortHasNoArgs(t *testing.T) {
	r := Builtin()
	h := &fakeHost{efforts: []string{"low", "high"}, effort: "high"}

	if !r.Dispatch("/effort", h) {
		t.Fatal("Dispatch(/effort) = false, want true")
	}
	want := "Effort levels:\n  low\n* high"
	if len(h.notes) != 1 || h.notes[0] != want {
		t.Fatalf("notes = %q, want %q", h.notes, want)
	}
	if len(h.setEfforts) != 0 {
		t.Fatalf("setEfforts = %q, want no change without an argument", h.setEfforts)
	}
}

func TestShouldSetEffortWhenEffortHasArgument(t *testing.T) {
	r := Builtin()
	h := &fakeHost{}

	if !r.Dispatch("/effort low", h) {
		t.Fatal("Dispatch(/effort low) = false, want true")
	}
	if len(h.setEfforts) != 1 || h.setEfforts[0] != "low" {
		t.Fatalf("setEfforts = %q, want low", h.setEfforts)
	}
	if len(h.notes) != 1 || h.notes[0] != "effort: low" {
		t.Fatalf("notes = %q, want effort: low", h.notes)
	}
}

func TestShouldNoteEffortFailureWhenSetEffortErrors(t *testing.T) {
	r := Builtin()
	h := &fakeHost{effortErr: errors.New("bad level")}

	_ = r.Dispatch("/effort bogus", h)

	if len(h.notes) != 1 || !strings.Contains(h.notes[0], "could not set effort: bad level") {
		t.Fatalf("notes = %q, want the effort failure noted", h.notes)
	}
}

func TestShouldRefuseEffortChangeWhenTurnBusy(t *testing.T) {
	r := Builtin()
	h := &fakeHost{busy: true}

	_ = r.Dispatch("/effort low", h)

	if len(h.setEfforts) != 0 {
		t.Fatalf("setEfforts = %q, want no change while busy", h.setEfforts)
	}
	if len(h.notes) != 1 || !strings.Contains(h.notes[0], "cannot change effort") {
		t.Fatalf("notes = %q, want a busy refusal", h.notes)
	}
}
