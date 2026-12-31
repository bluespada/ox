package mcp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
)

// writeScript writes an executable shell script and returns its path.
func writeScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "server.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestShouldKeepStderrTailInConnectError(t *testing.T) {
	script := writeScript(t, `echo "boom: missing API key" >&2
exit 1
`)
	cfg := &config.MCPServer{Name: "bad", Transport: config.TransportStdio, Command: script, TimeoutMs: 3000}
	_, err := dialProduction(context.Background(), cfg, nil, nil, "")
	if err == nil {
		t.Fatal("want a connect error")
	}
	if !strings.Contains(err.Error(), "boom: missing API key") {
		t.Fatalf("err = %q, want the child's stderr tail in it", err.Error())
	}
}

func TestShouldStartServerInItsOwnProcessGroup(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "sleep 30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	pgid, err := syscall.Getpgid(pid)
	if err != nil {
		t.Fatal(err)
	}
	if pgid != pid {
		t.Fatalf("pgid = %d, want the child's own pid %d", pgid, pid)
	}
	terminateGroup(cmd, 50*time.Millisecond)
}

func TestShouldKillChildProcessWhenGroupIsTerminated(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	cmd := exec.Command("/bin/sh", "-c",
		"sleep 30 & echo $! > "+pidFile+"; wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := waitPidFile(t, pidFile)
	terminateGroup(cmd, 200*time.Millisecond)
	// The child is reaped by init once its parent dies, so allow a moment for
	// the process table to settle.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && processAlive(pid) {
		time.Sleep(10 * time.Millisecond)
	}
	if alive := processAlive(pid); alive {
		t.Fatalf("child pid %d still alive after the group was terminated", pid)
	}
}

func TestShouldTerminateWithoutPanicWhenCommandNeverStarted(t *testing.T) {
	terminateGroup(&exec.Cmd{}, time.Millisecond)
	terminateGroup(nil, time.Millisecond)
}

func waitPidFile(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(path)
		if err == nil {
			if pid, perr := strconv.Atoi(strings.TrimSpace(string(raw))); perr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("pid file %s never appeared", path)
	return 0
}

// processAlive reports whether pid still exists. A reaped process makes kill
// return ESRCH.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil
}

func TestShouldReportOneLineWhenStderrHasNewlines(t *testing.T) {
	err := connectError("s", os.ErrClosed, "line one\nline two\n")
	if !strings.Contains(err.Error(), "line one line two") {
		t.Fatalf("err = %q, want the newlines flattened", err.Error())
	}
}
