package tui

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strings"
)

// Line reads lines and writes plain text for the non-TUI interactive path.
type Line struct {
	in     *bufio.Reader
	out    io.Writer
	prompt bool
}

// NewLine returns a Line that prompts when in is a terminal.
func NewLine(in io.Reader, out io.Writer) *Line {
	return &Line{in: bufio.NewReader(in), out: out, prompt: isTerminal(in)}
}

// Prompt writes the "> " indicator when enabled.
func (l *Line) Prompt() error {
	if !l.prompt {
		return nil
	}
	_, err := io.WriteString(l.out, "> ")
	return err
}

// ReadLine returns one line without its trailing newline. EOF with no text
// returns io.EOF.
func (l *Line) ReadLine() (string, error) {
	line, err := l.in.ReadString('\n')
	text := strings.TrimRight(line, "\r\n")
	if errors.Is(err, io.EOF) && text != "" {
		return text, nil
	}
	if err != nil {
		return "", err
	}
	return text, nil
}

// Write appends text without a newline.
func (l *Line) Write(text string) error {
	_, err := io.WriteString(l.out, text)
	return err
}

// WriteLine appends text followed by a newline.
func (l *Line) WriteLine(text string) error {
	_, err := io.WriteString(l.out, text+"\n")
	return err
}

func isTerminal(in io.Reader) bool {
	file, ok := in.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
