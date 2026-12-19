// Package tui provides a minimal line-oriented terminal view.
package tui

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strings"
)

// App reads lines and writes plain text.
type App struct {
	in     *bufio.Reader
	out    io.Writer
	prompt bool
}

// New returns an App that prompts when in is a terminal.
func New(in io.Reader, out io.Writer) *App {
	return &App{in: bufio.NewReader(in), out: out, prompt: isTerminal(in)}
}

// Prompt writes the "> " indicator when enabled.
func (a *App) Prompt() error {
	if !a.prompt {
		return nil
	}
	_, err := io.WriteString(a.out, "> ")
	return err
}

// ReadLine returns one line without its trailing newline. EOF with no text
// returns io.EOF.
func (a *App) ReadLine() (string, error) {
	line, err := a.in.ReadString('\n')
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
func (a *App) Write(text string) error {
	_, err := io.WriteString(a.out, text)
	return err
}

// WriteLine appends text followed by a newline.
func (a *App) WriteLine(text string) error {
	_, err := io.WriteString(a.out, text+"\n")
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
