// Package commands holds the slash commands the composer completes and
// submits run.
package commands

import (
	"errors"
	"fmt"
	"strings"

	"github.com/bluespada/ox/internal/tui/complete"
)

// ErrInvalidCommand reports a command missing its name or Run.
var ErrInvalidCommand = errors.New("commands: invalid command")

// ErrDuplicateCommand reports a second command with the same name.
var ErrDuplicateCommand = errors.New("commands: duplicate command")

// SessionRow is one resumable session offered by /resume.
type SessionRow struct {
	ID        string
	CWD       string
	Preview   string
	UpdatedAt string
	Entries   int
	Turns     int
	// Model and Effort are the session's saved choices, empty when it
	// followed the configured defaults.
	Model  string
	Effort string
}

// Host is what a command acts on: the screen's turn state, transcript, and
// session list.
type Host interface {
	// Busy reports whether a turn is running.
	Busy() bool
	// ResetDraft clears the composer draft and caret before the command runs.
	ResetDraft()
	// ClearTranscript removes every transcript entry.
	ClearTranscript()
	// Note appends a system note to the transcript.
	Note(text string)
	// Quit stops the screen loop.
	Quit()
	// NewSession ends the active session so the next turn starts a new one.
	NewSession() error
	// ResumeSession loads an existing session and replays its transcript.
	ResumeSession(id string) error
	// Sessions returns the sessions matching query, newest first.
	Sessions(query string) []SessionRow
	// OpenSessionPicker shows the interactive resume picker.
	OpenSessionPicker()
	// ToggleShortcuts opens or closes the shortcut help panel.
	ToggleShortcuts()
	// Models returns every configured model reference, provider/model form.
	Models() []string
	// Model returns the current model reference.
	Model() string
	// SetModel switches to the model named ref and reports why when it cannot.
	SetModel(ref string) error
	// Efforts returns the reasoning effort levels a model accepts.
	Efforts() []string
	// Effort returns the current reasoning effort.
	Effort() string
	// SetEffort sets the reasoning effort and reports why when it cannot.
	SetEffort(level string) error
	// Compact starts a manual context compaction.
	Compact()
}

// Command is one composer command. Run replaces starting a turn: the prompt
// is not sent to the model.
type Command struct {
	Name        string
	Args        string
	Description string
	Category    string
	Run         func(r *Registry, h Host, args string)
}

// Registry holds the slash commands by name in registration order.
type Registry struct {
	commands map[string]Command
	order    []string
}

// New returns an empty registry.
func New() *Registry {
	return &Registry{commands: map[string]Command{}}
}

// Builtin returns a registry holding the commands ox ships with.
func Builtin() *Registry {
	r := New()
	for _, cmd := range []Command{
		{Name: "help", Description: "Show the keys and commands", Category: "General", Run: cmdHelp},
		{Name: "new", Description: "Start a new session", Category: "Session", Run: cmdNew},
		{Name: "resume", Args: "[session-id]", Description: "Resume an earlier session", Category: "Session", Run: cmdResume},
		{Name: "model", Args: "[provider/model]", Description: "Switch the model for this session", Category: "Model", Run: cmdModel},
		{Name: "effort", Args: "[level]", Description: "Set the reasoning effort for this session", Category: "Model", Run: cmdEffort},
		{Name: "compact", Description: "Summarize the context to free room", Category: "Session", Run: cmdCompact},
		{Name: "clear", Description: "Clear the transcript", Category: "General", Run: cmdClear},
		{Name: "quit", Description: "Leave ox", Category: "General", Run: cmdQuit},
	} {
		_ = r.Register(cmd)
	}
	return r
}

// Register adds cmd. A missing name, nil Run, or duplicate name is an error.
func (r *Registry) Register(cmd Command) error {
	switch {
	case cmd.Name == "":
		return fmt.Errorf("%w: empty name", ErrInvalidCommand)
	case cmd.Run == nil:
		return fmt.Errorf("%w: %q has no Run", ErrInvalidCommand, cmd.Name)
	}
	if _, exists := r.commands[cmd.Name]; exists {
		return fmt.Errorf("%w: %q already registered", ErrDuplicateCommand, cmd.Name)
	}
	r.commands[cmd.Name] = cmd
	r.order = append(r.order, cmd.Name)
	return nil
}

// List returns every registered command in registration order.
func (r *Registry) List() []Command {
	out := make([]Command, 0, len(r.order))
	for _, name := range r.order {
		out = append(out, r.commands[name])
	}
	return out
}

// Lookup returns the command named name.
func (r *Registry) Lookup(name string) (Command, bool) {
	cmd, ok := r.commands[name]
	return cmd, ok
}

// Completions returns the menu items for every registered command.
func (r *Registry) Completions() []complete.Completion {
	cmds := r.List()
	out := make([]complete.Completion, 0, len(cmds))
	for _, cmd := range cmds {
		out = append(out, complete.Completion{
			Value:       cmd.Name,
			Label:       "/" + cmd.Name,
			Args:        cmd.Args,
			Description: cmd.Description,
			Category:    cmd.Category,
		})
	}
	return out
}

// Dispatch runs the slash command in prompt and reports whether it did. An
// unknown /word is not a command, so the caller sends it to the model.
func (r *Registry) Dispatch(prompt string, h Host) bool {
	name, args, _ := strings.Cut(strings.TrimPrefix(prompt, "/"), " ")
	cmd, ok := r.commands[name]
	if !ok {
		return false
	}
	h.ResetDraft()
	cmd.Run(r, h, strings.TrimSpace(args))
	return true
}

func cmdHelp(_ *Registry, h Host, _ string) { h.ToggleShortcuts() }

func cmdModel(_ *Registry, h Host, args string) {
	if h.Busy() {
		h.Note("cannot switch model while a turn runs; press esc first")
		return
	}
	if args == "" {
		h.Note(modelChoices(h))
		return
	}
	if err := h.SetModel(args); err != nil {
		h.Note("could not switch model: " + err.Error())
		return
	}
	h.Note("model: " + h.Model())
}

// modelChoices lists the models with the current one marked.
func modelChoices(h Host) string {
	models := h.Models()
	if len(models) == 0 {
		return "models: none configured yet"
	}
	current := h.Model()
	lines := make([]string, 0, len(models)+1)
	lines = append(lines, "Models:")
	for _, ref := range models {
		marker := "  "
		if ref == current {
			marker = "* "
		}
		lines = append(lines, marker+ref)
	}
	return strings.Join(lines, "\n")
}

func cmdEffort(_ *Registry, h Host, args string) {
	if h.Busy() {
		h.Note("cannot change effort while a turn runs; press esc first")
		return
	}
	if args == "" {
		efforts := h.Efforts()
		lines := make([]string, 0, len(efforts)+1)
		lines = append(lines, "Effort levels:")
		for _, level := range efforts {
			marker := "  "
			if level == h.Effort() {
				marker = "* "
			}
			lines = append(lines, marker+level)
		}
		h.Note(strings.Join(lines, "\n"))
		return
	}
	if err := h.SetEffort(args); err != nil {
		h.Note("could not set effort: " + err.Error())
		return
	}
	h.Note("effort: " + h.Effort())
}

func cmdCompact(_ *Registry, h Host, _ string) {
	if h.Busy() {
		h.Note("cannot compact while a turn runs; press esc first")
		return
	}
	h.Compact()
}

func cmdClear(_ *Registry, h Host, _ string) {
	if h.Busy() {
		h.Note("cannot clear the transcript while a turn runs; press esc first")
		return
	}
	h.ClearTranscript()
}

func cmdNew(_ *Registry, h Host, _ string) {
	if h.Busy() {
		h.Note("cannot start a new session while a turn runs; press esc first")
		return
	}
	if err := h.NewSession(); err != nil {
		h.Note("could not start a new session: " + err.Error())
		return
	}
	h.ClearTranscript()
	h.Note("new session")
}

func cmdResume(_ *Registry, h Host, args string) {
	if h.Busy() {
		h.Note("cannot resume a session while a turn runs; press esc first")
		return
	}
	if args == "" {
		h.OpenSessionPicker()
		return
	}
	if err := h.ResumeSession(args); err != nil {
		h.Note("could not resume session: " + err.Error())
	}
}

func cmdQuit(_ *Registry, h Host, _ string) {
	h.Quit()
}
