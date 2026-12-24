package commands

import (
	"strings"
	"testing"
)

func TestShouldStartCompactionWhenCompactCommandDispatches(t *testing.T) {
	r := Builtin()
	h := &fakeHost{}
	if !r.Dispatch("/compact", h) {
		t.Fatal("Dispatch(/compact) = false, want the command handled")
	}
	if h.compacts != 1 {
		t.Fatalf("compacts = %d, want 1", h.compacts)
	}
	if h.resets != 1 {
		t.Fatalf("resets = %d, want the draft reset before running", h.resets)
	}
}

func TestShouldRefuseToCompactWhileATurnRuns(t *testing.T) {
	r := Builtin()
	h := &fakeHost{busy: true}
	if !r.Dispatch("/compact", h) {
		t.Fatal("Dispatch(/compact) = false, want the command handled")
	}
	if h.compacts != 0 {
		t.Fatalf("compacts = %d, want none while busy", h.compacts)
	}
	if last := h.notes[len(h.notes)-1]; !strings.Contains(last, "cannot compact while a turn runs") {
		t.Fatalf("note = %q, want the busy refusal", last)
	}
}
