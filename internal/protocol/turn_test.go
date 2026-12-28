package protocol

import (
	"encoding/json"
	"testing"
)

func TestShouldReturnCodemodeStatusWhenArgumentsCarryStatus(t *testing.T) {
	got := ToolStatus("codemode", json.RawMessage(`{"code":"await grep()","status":"grep files"}`))

	if got != "grep files" {
		t.Fatalf("ToolStatus() = %q, want grep files", got)
	}
}

func TestShouldReturnToolNameWhenArgumentsHaveNoStatus(t *testing.T) {
	got := ToolStatus("codemode", json.RawMessage(`{"code":"1+1"}`))

	if got != "codemode" {
		t.Fatalf("ToolStatus() = %q, want codemode", got)
	}
}

func TestShouldReturnWorkingWhenToolHasNoName(t *testing.T) {
	got := ToolStatus("", nil)

	if got != StatusWorking {
		t.Fatalf("ToolStatus() = %q, want %q", got, StatusWorking)
	}
}
