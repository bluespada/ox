// Package shell provides the shell, shell_output, and shell_kill tools.
//
// The shell tool runs a command with the configured shell in the workspace
// directory and returns an object with separate stdout, stderr, and exit code.
// With background set it starts the command in the background and returns an
// id. shell_output reads the accumulated output and current state without
// blocking; shell_kill stops the background command.
package shell

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

// Tool names exposed to the model.
const (
	Name       = "shell"
	OutputName = "shell_output"
	KillName   = "shell_kill"
)

// Result is the object returned by shell, shell_output, and shell_kill.
// ExitCode is nil while a background command is still running or after a
// timeout.
type Result struct {
	ID       string `json:"id,omitempty"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode *int   `json:"exitCode,omitempty"`
	Running  bool   `json:"running"`
	TimedOut bool   `json:"timedOut,omitempty"`
}

type shellArguments struct {
	Command    string `json:"command"`
	Timeout    int    `json:"timeout"`
	Background bool   `json:"background"`
}

type idArguments struct {
	ID string `json:"id"`
}

type run struct {
	mu       sync.Mutex
	stdout   bytes.Buffer
	stderr   bytes.Buffer
	done     chan struct{}
	exitCode int
	cancel   context.CancelFunc
}

func (r *run) WriteStdout(data []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stdout.Write(data)
}

func (r *run) WriteStderr(data []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stderr.Write(data)
}

func (r *run) finished() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

func (r *run) result(id string) Result {
	r.mu.Lock()
	result := Result{ID: id, Stdout: r.stdout.String(), Stderr: r.stderr.String()}
	exitCode := r.exitCode
	r.mu.Unlock()
	if r.finished() {
		result.ExitCode = &exitCode
		return result
	}
	result.Running = true
	return result
}

// Manager owns the shell tools and their background runs.
type Manager struct {
	mu        sync.Mutex
	cwd       string
	shellPath string
	next      int
	runs      map[string]*run
}

// New returns the shell, shell_output, and shell_kill tools for cwd using
// shellPath.
func New(cwd, shellPath string) []tools.Function {
	manager := &Manager{
		cwd:       cwd,
		shellPath: shellPath,
		runs:      map[string]*run{},
	}
	return []tools.Function{
		&shellFunction{manager: manager},
		&outputFunction{manager: manager},
		&killFunction{manager: manager},
	}
}

type shellFunction struct {
	manager *Manager
}

type outputFunction struct {
	manager *Manager
}

type killFunction struct {
	manager *Manager
}

// Definition returns the shell tool schema.
func (t *shellFunction) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        Name,
		Description: "Run a shell command in the working directory. Returns stdout, stderr, exitCode, and running. For file names use find. For file contents use grep. Their output is grouped and capped. Raw rg or fd output costs more tokens. Use shell rg or fd only when find or grep cannot express the query. Set background=true to start without waiting. Then call shell_output or shell_kill with the returned id.",
		Parameters: []protocol.Property{
			protocol.Required("command", "Shell command to execute.", protocol.String()),
			protocol.Optional("timeout", "Timeout in seconds. Omit for no timeout.", protocol.Integer()),
			protocol.Optional("background", "Start the command in the background and return an id for shell_output.", protocol.Boolean()),
		},
		Returns:      resultValue(),
		RenderCall:   RenderCall,
		RenderResult: RenderResult,
		RenderMeta:   RenderMeta,
	}
}

// Definition returns the shell_output tool schema.
func (t *outputFunction) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        OutputName,
		Description: "Check a background shell command without waiting. Returns output so far and running state.",
		Parameters: []protocol.Property{
			protocol.Required("id", "Id returned by shell when the command was started in the background.", protocol.String()),
		},
		Returns:      resultValue(),
		RenderCall:   RenderOutputCall,
		RenderResult: RenderResult,
		RenderMeta:   RenderMeta,
	}
}

// Definition returns the shell_kill tool schema.
func (t *killFunction) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        KillName,
		Description: "Stop a background shell command. Returns its final output and exit code.",
		Parameters: []protocol.Property{
			protocol.Required("id", "Id returned by shell when the command was started in the background.", protocol.String()),
		},
		Returns:      resultValue(),
		RenderCall:   RenderKillCall,
		RenderResult: RenderResult,
		RenderMeta:   RenderMeta,
	}
}

func resultValue() protocol.Value {
	return protocol.Object(
		protocol.Optional("id", "Background run id.", protocol.String()),
		protocol.Required("stdout", "Standard output.", protocol.String()),
		protocol.Required("stderr", "Standard error.", protocol.String()),
		protocol.Optional("exitCode", "Exit code once the command has exited.", protocol.Integer()),
		protocol.Required("running", "Whether the command is still running.", protocol.Boolean()),
		protocol.Optional("timedOut", "Whether the command hit its timeout.", protocol.Boolean()),
	)
}

// Call runs the shell command.
func (t *shellFunction) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	args, err := tools.DecodeArguments[shellArguments](raw)
	if err != nil {
		return nil, err
	}
	if args.Command == "" {
		return nil, fmt.Errorf("%w: command is required", tools.ErrInvalidArguments)
	}
	if args.Timeout < 0 {
		return nil, fmt.Errorf("%w: timeout must be non-negative", tools.ErrInvalidArguments)
	}
	if args.Background {
		id, err := t.manager.start(args.Command)
		if err != nil {
			return nil, err
		}
		return Result{ID: id, Running: true}, nil
	}
	return t.manager.run(ctx, args.Command, args.Timeout)
}

// Call reports the current output and state of a background shell command
// without waiting.
func (t *outputFunction) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	args, err := tools.DecodeArguments[idArguments](raw)
	if err != nil {
		return nil, err
	}
	if args.ID == "" {
		return nil, fmt.Errorf("%w: id is required", tools.ErrInvalidArguments)
	}
	r, ok := t.manager.lookup(args.ID)
	if !ok {
		return nil, fmt.Errorf("shell_output: unknown id %q", args.ID)
	}
	return r.result(args.ID), nil
}

// Call stops a background shell command and returns its final output and
// state.
func (t *killFunction) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	args, err := tools.DecodeArguments[idArguments](raw)
	if err != nil {
		return nil, err
	}
	if args.ID == "" {
		return nil, fmt.Errorf("%w: id is required", tools.ErrInvalidArguments)
	}
	r, ok := t.manager.lookup(args.ID)
	if !ok {
		return nil, fmt.Errorf("shell_kill: unknown id %q", args.ID)
	}
	r.cancel()
	select {
	case <-r.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return r.result(args.ID), nil
}

func (m *Manager) lookup(id string) (*run, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	return r, ok
}

func (m *Manager) run(ctx context.Context, command string, timeoutSeconds int) (Result, error) {
	runCtx := ctx
	if timeoutSeconds > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(timeoutSeconds)*time.Second)
		defer cancel()
	}
	cmd := newCommand(runCtx, m.shellPath, command)
	cmd.Dir = m.cwd
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	result := Result{Stdout: stdout.String(), Stderr: stderr.String()}
	if runCtx.Err() == context.DeadlineExceeded {
		result.TimedOut = true
		return result, nil
	}
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err == nil {
		code := 0
		result.ExitCode = &code
		return result, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code := exitErr.ExitCode()
		result.ExitCode = &code
		return result, nil
	}
	return Result{}, fmt.Errorf("shell: %w", err)
}

func (m *Manager) start(command string) (string, error) {
	runCtx, cancel := context.WithCancel(context.Background())
	r := &run{done: make(chan struct{}), cancel: cancel}
	cmd := newCommand(runCtx, m.shellPath, command)
	cmd.Dir = m.cwd
	cmd.Stdout = writerFunc(r.WriteStdout)
	cmd.Stderr = writerFunc(r.WriteStderr)
	if err := cmd.Start(); err != nil {
		cancel()
		return "", fmt.Errorf("shell: %w", err)
	}
	m.mu.Lock()
	id := strconv.Itoa(m.next)
	m.next++
	m.runs[id] = r
	m.mu.Unlock()
	go func() {
		err := cmd.Wait()
		r.mu.Lock()
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				r.exitCode = exitErr.ExitCode()
			} else {
				r.exitCode = -1
			}
		}
		r.mu.Unlock()
		close(r.done)
	}()
	return id, nil
}

type writerFunc func([]byte) (int, error)

func (fn writerFunc) Write(data []byte) (int, error) {
	return fn(data)
}

func newCommand(ctx context.Context, shellPath, command string) *exec.Cmd {
	return exec.CommandContext(ctx, shellPath, shellArgs(shellPath, command)...)
}

func shellArgs(shellPath, command string) []string {
	base := strings.ToLower(filepath.Base(shellPath))
	switch base {
	case "cmd", "cmd.exe":
		return []string{"/C", command}
	case "powershell", "powershell.exe", "pwsh", "pwsh.exe":
		return []string{"-Command", command}
	default:
		return []string{"-c", command}
	}
}
