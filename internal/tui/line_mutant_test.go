package tui

import (
	"io"
	"strings"
	"testing"
)

func TestShouldPreserveSpacesWhenReadLineTrimsNewline(t *testing.T) {
	app := NewLine(strings.NewReader("  hello  \n"), io.Discard)

	got, err := app.ReadLine()
	if err != nil {
		t.Fatalf("ReadLine() error = %v", err)
	}
	if got != "  hello  " {
		t.Errorf("line = %q, want `  hello  `", got)
	}
}

func TestShouldReturnEmptyLineWhenReadLineReadsBlankLine(t *testing.T) {
	app := NewLine(strings.NewReader("\n"), io.Discard)

	got, err := app.ReadLine()
	if err != nil {
		t.Fatalf("ReadLine() error = %v", err)
	}
	if got != "" {
		t.Errorf("line = %q, want empty", got)
	}
}
