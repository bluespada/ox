// Package logger configures the standard log package and adds named scopes so
// every line shows which path it came from.
package logger

import (
	"fmt"
	"io"
	"log"
	"os"
	"strings"
)

func init() {
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	log.SetPrefix("")
}

// Disable sends log output to io.Discard until the returned function runs.
// The TUI calls it while it owns the terminal so stderr output cannot draw
// over the rendered screen.
func Disable() func() {
	prev := log.Writer()
	log.SetOutput(io.Discard)
	return func() { log.SetOutput(prev) }
}

// Scope is one named path in the log tree, such as "runtime" or "agent/turn".
type Scope struct {
	path string
}

// NewScope returns a scope rooted at name.
func NewScope(name string) *Scope {
	return &Scope{path: strings.Trim(strings.TrimSpace(name), "/")}
}

// Child returns a nested scope shown as parent/name.
func (s *Scope) Child(name string) *Scope {
	name = strings.Trim(strings.TrimSpace(name), "/")
	if s == nil || s.path == "" {
		return NewScope(name)
	}
	if name == "" {
		return s
	}
	return &Scope{path: s.path + "/" + name}
}

func (s *Scope) name() string {
	if s == nil || s.path == "" {
		return "ox"
	}
	return s.path
}

func (s *Scope) logf(level, format string, args ...any) {
	log.Printf("%s %s: %s", level, s.name(), fmt.Sprintf(format, args...))
}

// Debugf logs at DEBUG level with the scope path.
func (s *Scope) Debugf(format string, args ...any) { s.logf("DEBUG", format, args...) }

// Infof logs at INFO level with the scope path.
func (s *Scope) Infof(format string, args ...any) { s.logf("INFO", format, args...) }

// Warnf logs at WARN level with the scope path.
func (s *Scope) Warnf(format string, args ...any) { s.logf("WARN", format, args...) }

// Errorf logs at ERROR level with the scope path.
func (s *Scope) Errorf(format string, args ...any) { s.logf("ERROR", format, args...) }

var root = NewScope("ox")

// Debugf logs from the root ox scope.
func Debugf(format string, args ...any) { root.Debugf(format, args...) }

// Infof logs from the root ox scope.
func Infof(format string, args ...any) { root.Infof(format, args...) }

// Warnf logs from the root ox scope.
func Warnf(format string, args ...any) { root.Warnf(format, args...) }

// Errorf logs from the root ox scope.
func Errorf(format string, args ...any) { root.Errorf(format, args...) }
