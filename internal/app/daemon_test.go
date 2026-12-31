package app

import (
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
