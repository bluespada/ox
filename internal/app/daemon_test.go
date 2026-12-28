package app

import (
	"context"
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/config"
)

func TestShouldOverrideConfigDaemonWhenNoDaemonFlagSet(t *testing.T) {
	enabled := true
	settings := &config.Settings{Daemon: &config.Daemon{Enabled: &enabled}}
	if !(&Options{}).DaemonEnabled(settings) {
		t.Error("DaemonEnabled() = false, want true when settings enable the daemon")
	}
	if (&Options{NoDaemon: true}).DaemonEnabled(settings) {
		t.Error("DaemonEnabled() = true, want false when --no-daemon is set")
	}
	disabled := false
	settings.Daemon.Enabled = &disabled
	if (&Options{}).DaemonEnabled(settings) {
		t.Error("DaemonEnabled() = true, want false when settings disable the daemon")
	}
}

func TestShouldDefaultDaemonLogLevelToWarn(t *testing.T) {
	got, err := daemonDefaults(&DaemonOptions{})
	if err != nil {
		t.Fatalf("daemonDefaults() error = %v", err)
	}
	if got.LogLevel != "warn" {
		t.Fatalf("LogLevel = %q, want warn by default", got.LogLevel)
	}
	if _, err := daemonDefaults(&DaemonOptions{LogLevel: "trace"}); err == nil {
		t.Fatal("daemonDefaults(trace) error = nil, want invalid log level")
	}
}

func TestShouldReturnUnimplementedWhenDaemonUDPModeRequested(t *testing.T) {
	err := Daemon(context.Background(), DaemonStart, &DaemonOptions{Mode: config.DaemonUDP, Port: config.DefaultDaemonPort})
	if !errors.Is(err, ErrDaemonUDPUnimplemented) {
		t.Fatalf("Daemon() error = %v, want ErrDaemonUDPUnimplemented", err)
	}
}
