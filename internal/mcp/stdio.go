package mcp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bluespada/ox/internal/config"
)

// stderrTailBytes is how much child stderr the connect error keeps.
const stderrTailBytes = 2048

// stdioTerminate bounds the wait for a child to exit after its process group
// is signalled.
const stdioTerminate = 2 * time.Second

// stdinCloseGrace is how long a server gets to exit after its stdin closes.
const stdinCloseGrace = 500 * time.Millisecond

// tailBuffer keeps the last N bytes written to it.
type tailBuffer struct {
	limit int
	buf   bytes.Buffer
}

func newTailBuffer(limit int) *tailBuffer { return &tailBuffer{limit: limit} }

// Write appends p, trims the front, and reports every byte taken.
func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf.Write(p)
	if over := t.buf.Len() - t.limit; over > 0 {
		t.buf.Next(over)
	}
	return len(p), nil
}

// String returns the tail as one trimmed line.
func (t *tailBuffer) String() string { return strings.TrimSpace(t.buf.String()) }

// expandHome turns a leading ~ or ~/ into the home directory.
func expandHome(path, home string) string {
	if home == "" {
		return path
	}
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[2:])
	}
	return path
}

// commandTransport starts one stdio server in its own process group.
type commandTransport struct {
	cfg       *config.MCPServer
	expand    func(string) string
	home      string
	workdir   string
	terminate time.Duration
	tail      *tailBuffer
}

// Connect starts the command and speaks MCP over its stdin and stdout.
func (t *commandTransport) Connect(ctx context.Context) (sdkmcp.Connection, error) {
	if t.terminate <= 0 {
		t.terminate = stdioTerminate
	}
	if t.tail == nil {
		t.tail = newTailBuffer(stderrTailBytes)
	}
	if t.expand == nil {
		t.expand = expandRef
	}
	if t.cfg == nil {
		return nil, fmt.Errorf("mcp: stdio transport has no server config")
	}
	args := make([]string, len(t.cfg.Args))
	for i, arg := range t.cfg.Args {
		args[i] = t.expand(expandHome(arg, t.home))
	}
	cmd := exec.Command(t.expand(expandHome(t.cfg.Command, t.home)), args...)
	// A new process group lets Close signal the whole tree the server started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if env := t.expandedEnv(); len(env) > 0 {
		cmd.Env = mergeEnv(env)
	}
	cmd.Dir = t.resolveDir()
	cmd.Stderr = t.tail
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("mcp: server %q: stdin: %w", t.cfg.Name, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("mcp: server %q: stdout: %w", t.cfg.Name, err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("mcp: server %q: start: %w", t.cfg.Name, err)
	}
	transport := &sdkmcp.IOTransport{Reader: stdout, Writer: stdin, MaxLineLength: sdkmcp.DefaultMaxLineLength}
	conn, err := transport.Connect(ctx)
	if err != nil {
		t.kill(cmd)
		return nil, err
	}
	return &processConn{Connection: conn, cmd: cmd, stdin: stdin, terminate: t.terminate}, nil
}

// resolveDir is the directory the child starts in.
func (t *commandTransport) resolveDir() string {
	dir := strings.TrimSpace(expandHome(t.cfg.Cwd, t.home))
	switch {
	case dir == "":
		return t.workdir
	case filepath.IsAbs(dir):
		return dir
	case t.workdir == "":
		return dir
	default:
		return filepath.Join(t.workdir, dir)
	}
}

func (t *commandTransport) expandedEnv() map[string]string {
	if len(t.cfg.Env) == 0 {
		return nil
	}
	out := make(map[string]string, len(t.cfg.Env))
	for k, v := range t.cfg.Env {
		out[k] = t.expand(v)
	}
	return out
}

// stderr returns the tail the child wrote so far.
func (t *commandTransport) stderr() string { return t.tail.String() }

// kill terminates the child's whole process group.
func (t *commandTransport) kill(cmd *exec.Cmd) { terminateGroup(cmd, t.terminate) }

// processConn stops the server by closing stdin, then signalling its group.
type processConn struct {
	sdkmcp.Connection
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	terminate time.Duration
}

// Close stops the connection and the whole process group behind it.
func (c *processConn) Close() error {
	err := c.Connection.Close()
	if c.stdin != nil {
		_ = c.stdin.Close()
	}
	terminateGroup(c.cmd, c.terminate)
	return err
}

// terminateGroup signals -pid so the server's children die too, SIGTERM then
// SIGKILL, and reaps the child.
func terminateGroup(cmd *exec.Cmd, wait time.Duration) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	reaped := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(reaped)
	}()
	select {
	case <-reaped:
		return
	case <-time.After(stdinCloseGrace):
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	select {
	case <-reaped:
		return
	case <-time.After(wait):
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	select {
	case <-reaped:
	case <-time.After(wait):
	}
}

// connectError folds the stderr tail into a connect error.
func connectError(name string, err error, stderr string) error {
	if err == nil {
		return nil
	}
	if strings.TrimSpace(stderr) == "" {
		return fmt.Errorf("mcp: server %q: connect: %w", name, err)
	}
	return fmt.Errorf("mcp: server %q: connect: %w: %s", name, err, oneLine(stderr))
}

// oneLine flattens the tail into one line so it fits beside the error.
func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

var _ sdkmcp.Transport = (*commandTransport)(nil)
