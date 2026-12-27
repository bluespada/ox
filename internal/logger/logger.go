// Package logger configures the standard log package and adds named scopes so
// every line shows which path it came from.
package logger

import (
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync/atomic"
)

// Level is the minimum severity the logger emits. The zero value is Debug.
type Level uint8

const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
)

// String returns the lowercase level name used by flags and logs.
func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "debug"
	case LevelInfo:
		return "info"
	case LevelWarn:
		return "warn"
	case LevelError:
		return "error"
	default:
		return "unknown"
	}
}

func (l Level) label() string {
	return strings.ToUpper(l.String())
}

// ParseLevel accepts debug, info, warn, or error, ignoring case.
func ParseLevel(value string) (Level, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return LevelDebug, nil
	case "info":
		return LevelInfo, nil
	case "warn", "warning":
		return LevelWarn, nil
	case "error":
		return LevelError, nil
	default:
		return LevelWarn, fmt.Errorf("logger: invalid level %q (want debug, info, warn, or error)", value)
	}
}

var currentLevel atomic.Int32

func init() {
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	log.SetPrefix("")
	currentLevel.Store(int32(LevelWarn))
	hookTTRPC()
}

// SetLevel sets the minimum level later log calls emit. The initial level is
// warn; daemon start raises or lowers it with --log-level.
func SetLevel(level Level) { currentLevel.Store(int32(level)) }

// SetLevelString parses and sets the level in one call.
func SetLevelString(value string) error {
	level, err := ParseLevel(value)
	if err != nil {
		return err
	}
	SetLevel(level)
	return nil
}

// GetLevel returns the current minimum level.
func GetLevel() Level { return Level(currentLevel.Load()) }

// observer, when set, receives every formatted log record as level, scope,
// and message. The daemon installs one to stream logs over the event hub.
var observer atomic.Pointer[func(level, scope, message string)]

// Observe installs fn as the log observer and returns a restore function. A
// nil fn clears the observer.
func Observe(fn func(level, scope, message string)) func() {
	var prev *func(level, scope, message string)
	if fn != nil {
		prev = observer.Swap(&fn)
	} else {
		prev = observer.Swap(nil)
	}
	return func() { observer.Store(prev) }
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

func (s *Scope) logf(level Level, format string, args ...any) {
	if level < GetLevel() {
		return
	}
	message := fmt.Sprintf(format, args...)
	log.Printf("%s %s: %s", level.label(), s.name(), message)
	if fn := observer.Load(); fn != nil {
		(*fn)(level.label(), s.name(), message)
	}
}

// Debugf logs at DEBUG level with the scope path.
func (s *Scope) Debugf(format string, args ...any) { s.logf(LevelDebug, format, args...) }

// Infof logs at INFO level with the scope path.
func (s *Scope) Infof(format string, args ...any) { s.logf(LevelInfo, format, args...) }

// Warnf logs at WARN level with the scope path.
func (s *Scope) Warnf(format string, args ...any) { s.logf(LevelWarn, format, args...) }

// Errorf logs at ERROR level with the scope path.
func (s *Scope) Errorf(format string, args ...any) { s.logf(LevelError, format, args...) }

var root = NewScope("ox")

// Debugf logs from the root ox scope.
func Debugf(format string, args ...any) { root.Debugf(format, args...) }

// Infof logs from the root ox scope.
func Infof(format string, args ...any) { root.Infof(format, args...) }

// Warnf logs from the root ox scope.
func Warnf(format string, args ...any) { root.Warnf(format, args...) }

// Errorf logs from the root ox scope.
func Errorf(format string, args ...any) { root.Errorf(format, args...) }
