package app

import (
	"context"
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/config"
)

func TestShouldWireLocalConnectionWhenSettingsDisableDaemon(t *testing.T) {
	disabled := false
	snapshot := &config.Snapshot{Settings: &config.Settings{Daemon: &config.Daemon{Enabled: &disabled}}}
	app := NewApp(Options{})
	conn, err := app.wire(context.Background(), t.TempDir(), app.opts.DaemonEnabled(snapshot.Settings), snapshot)
	if err != nil {
		t.Fatalf("wire() error = %v", err)
	}
	defer conn.Cleanup()
	if conn.Redial != nil {
		t.Fatal("local wire set Redial, want nil")
	}
	client, err := conn.Dial(context.Background())
	if err != nil {
		t.Fatalf("local Dial() error = %v", err)
	}
	_ = client.Close()
}

func TestShouldWireDaemonConnectionWhenSettingsEnableDaemon(t *testing.T) {
	snapshot := &config.Snapshot{Settings: &config.Settings{}}
	app := NewApp(Options{})
	conn, err := app.wire(context.Background(), t.TempDir(), app.opts.DaemonEnabled(snapshot.Settings), snapshot)
	if err != nil {
		t.Fatalf("wire() error = %v", err)
	}
	defer conn.Cleanup()
	if conn.Dial == nil || conn.Redial == nil {
		t.Fatal("daemon wire missing Dial or Redial")
	}
}

func TestShouldMapDaemonSettingsIntoStartOptions(t *testing.T) {
	snapshot := &config.Snapshot{Settings: &config.Settings{Daemon: &config.Daemon{Type: config.DaemonIPC, Port: 9100}}}
	app := NewApp(Options{Model: "p/m", Effort: "high"})
	got := app.daemonOptions(snapshot)
	want := DaemonOptions{Mode: config.DaemonIPC, Port: 9100, Model: "p/m", Effort: "high"}
	if got != want {
		t.Fatalf("daemonOptions() = %+v, want %+v", got, want)
	}
	fallback := app.daemonOptions(nil)
	if fallback.Mode != config.DaemonIPC || fallback.Port != config.DefaultDaemonPort {
		t.Fatalf("daemonOptions(nil) = %+v, want ipc/default port", fallback)
	}
}

func TestShouldRejectUDPBeforeSpawningDaemon(t *testing.T) {
	err := startDaemon(context.Background(), &DaemonOptions{Mode: config.DaemonUDP})
	if !errors.Is(err, ErrDaemonUDPUnimplemented) {
		t.Fatalf("startDaemon(udp) error = %v, want ErrDaemonUDPUnimplemented", err)
	}
}
