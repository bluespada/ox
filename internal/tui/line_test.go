package tui

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestShouldWritePromptWhenPromptEnabled(t *testing.T) {
	var out bytes.Buffer
	app := &Line{in: bufio.NewReader(strings.NewReader("")), out: &out, prompt: true}

	if err := app.Prompt(); err != nil {
		t.Fatalf("Prompt() error = %v", err)
	}
	if got, want := out.String(), "> "; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
}

func TestShouldWriteNothingWhenPromptDisabled(t *testing.T) {
	var out bytes.Buffer
	app := NewLine(strings.NewReader(""), &out)

	if err := app.Prompt(); err != nil {
		t.Fatalf("Prompt() error = %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("out = %q, want empty", out.String())
	}
}

func TestShouldReturnTrimmedLineWhenReadLineHasNewline(t *testing.T) {
	app := NewLine(strings.NewReader("hello\r\n"), io.Discard)

	got, err := app.ReadLine()
	if err != nil {
		t.Fatalf("ReadLine() error = %v", err)
	}
	if got != "hello" {
		t.Errorf("line = %q, want hello", got)
	}
}

func TestShouldReturnPartialLineBeforeEOFWhenReadLineHasNoNewline(t *testing.T) {
	app := NewLine(strings.NewReader("hello"), io.Discard)

	got, err := app.ReadLine()
	if err != nil {
		t.Fatalf("ReadLine() error = %v", err)
	}
	if got != "hello" {
		t.Errorf("line = %q, want hello", got)
	}
	if _, err := app.ReadLine(); !errors.Is(err, io.EOF) {
		t.Errorf("second ReadLine error = %v, want io.EOF", err)
	}
}

func TestShouldReturnEOFWhenReadLineHasNoInput(t *testing.T) {
	app := NewLine(strings.NewReader(""), io.Discard)

	if _, err := app.ReadLine(); !errors.Is(err, io.EOF) {
		t.Errorf("ReadLine() error = %v, want io.EOF", err)
	}
}

func TestShouldWriteTextWithoutNewlineWhenWriteCalled(t *testing.T) {
	var out bytes.Buffer
	app := NewLine(strings.NewReader(""), &out)

	if err := app.Write("hello"); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if got, want := out.String(), "hello"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
}

func TestShouldWriteTextWithNewlineWhenWriteLineCalled(t *testing.T) {
	var out bytes.Buffer
	app := NewLine(strings.NewReader(""), &out)

	if err := app.WriteLine("hello"); err != nil {
		t.Fatalf("WriteLine() error = %v", err)
	}
	if got, want := out.String(), "hello\n"; got != want {
		t.Errorf("out = %q, want %q", got, want)
	}
}
