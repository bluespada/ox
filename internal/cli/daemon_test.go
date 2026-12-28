package cli

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/config"
)

func runDaemonCommand(t *testing.T, args []string) (action string, opts DaemonOptions, called bool, err error) {
	t.Helper()
	root := &Command{Use: "ox", Short: "root", RunE: func(context.Context, *Command, []string) error { return nil }}
	root.AddCommand(NewDaemonCommand(func(_ context.Context, name string, got DaemonOptions) error {
		action, opts, called = name, got, true
		return nil
	}))
	root.SetArgs(args)
	root.SetOut(io.Discard)
	err = root.ExecuteContext(context.Background())
	return action, opts, called, err
}

func TestShouldDispatchDaemonSubcommandsWithDefaultFlags(t *testing.T) {
	for _, name := range []string{"start", "stop", "restart"} {
		action, opts, called, err := runDaemonCommand(t, []string{"daemon", name})
		if err != nil {
			t.Fatalf("daemon %s error: %v", name, err)
		}
		if !called || action != name {
			t.Errorf("action = %q called = %v, want %q true", action, called, name)
		}
		if opts.Mode != config.DaemonIPC || opts.Port != config.DefaultDaemonPort {
			t.Errorf("opts = %+v, want ipc/%d", opts, config.DefaultDaemonPort)
		}
	}
}

func TestShouldParseDaemonModeAndPortFlags(t *testing.T) {
	action, opts, called, err := runDaemonCommand(t, []string{"daemon", "start", "-m", "udp", "-p", "9000"})
	if err != nil {
		t.Fatalf("daemon start error: %v", err)
	}
	if !called || action != "start" {
		t.Fatalf("action = %q called = %v, want start true", action, called)
	}
	if opts.Mode != "udp" || opts.Port != 9000 {
		t.Errorf("opts = %+v, want udp/9000", opts)
	}
}

func TestShouldParseDaemonLogLevelFlag(t *testing.T) {
	_, opts, called, err := runDaemonCommand(t, []string{"daemon", "start", "--log-level", "debug"})
	if err != nil || !called {
		t.Fatalf("daemon start error: %v called=%v", err, called)
	}
	if opts.LogLevel != "debug" {
		t.Fatalf("LogLevel = %q, want debug", opts.LogLevel)
	}
}

func TestShouldHideDaemonServeFromHelp(t *testing.T) {
	root := &Command{Use: "ox", Short: "root"}
	root.AddCommand(NewDaemonCommand(nil))
	var out bytes.Buffer
	root.SetArgs([]string{"daemon", "--help"})
	root.SetOut(&out)
	if err := root.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("daemon --help error: %v", err)
	}
	if strings.Contains(out.String(), "daemon serve") {
		t.Errorf("help lists hidden serve command: %q", out.String())
	}
}

func TestShouldSetNoDaemonFlagWhenPassed(t *testing.T) {
	got, _ := runWith(t, []string{"--no-daemon"})
	if !got.NoDaemon {
		t.Error("NoDaemon = false, want true")
	}
}

func TestShouldSetNoDaemonFlagFromMergedShortFlags(t *testing.T) {
	got, _ := runWith(t, []string{"-nstd"})
	if !got.NoDaemon || !got.NoSession || !got.NoSkills || !got.NoTools {
		t.Errorf("NoDaemon = %v NoSession = %v NoSkills = %v NoTools = %v, want all true", got.NoDaemon, got.NoSession, got.NoSkills, got.NoTools)
	}
}
func TestShouldParseDebugPprofOnDaemonStart(t *testing.T) {
	_, opts, called, err := runDaemonCommand(t, []string{"daemon", "start", "--debug-pprof"})
	if err != nil || !called {
		t.Fatalf("daemon start error: %v called=%v", err, called)
	}
	if opts.DebugPprof != DefaultDebugPprofPort {
		t.Errorf("DebugPprof = %d, want %d", opts.DebugPprof, DefaultDebugPprofPort)
	}
	_, opts, _, err = runDaemonCommand(t, []string{"daemon", "start", "--debug-pprof=9090"})
	if err != nil {
		t.Fatalf("daemon start error: %v", err)
	}
	if opts.DebugPprof != 9090 {
		t.Errorf("DebugPprof = %d, want 9090", opts.DebugPprof)
	}
}

func TestShouldParseDebugPprofOnDaemonRestartAndServe(t *testing.T) {
	for _, name := range []string{"restart", "serve"} {
		_, opts, called, err := runDaemonCommand(t, []string{"daemon", name, "--debug-pprof=9090"})
		if err != nil || !called {
			t.Fatalf("daemon %s error: %v called=%v", name, err, called)
		}
		if opts.DebugPprof != 9090 {
			t.Errorf("daemon %s DebugPprof = %d, want 9090", name, opts.DebugPprof)
		}
	}
}

func TestShouldLeaveDaemonDebugPprofOffWhenAbsent(t *testing.T) {
	_, opts, _, err := runDaemonCommand(t, []string{"daemon", "start"})
	if err != nil {
		t.Fatalf("daemon start error: %v", err)
	}
	if opts.DebugPprof != 0 {
		t.Errorf("DebugPprof = %d, want 0", opts.DebugPprof)
	}
}
