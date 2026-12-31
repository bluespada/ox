package daemon

import (
	"context"
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/config"
)

func TestShouldDefaultDaemonLogLevelToWarn(t *testing.T) {
	got, err := defaults(&Options{})
	if err != nil {
		t.Fatalf("defaults() error = %v", err)
	}
	if got.LogLevel != "warn" {
		t.Fatalf("LogLevel = %q, want warn by default", got.LogLevel)
	}
	if _, err := defaults(&Options{LogLevel: "trace"}); err == nil {
		t.Fatal("defaults(trace) error = nil, want invalid log level")
	}
}

func TestShouldReturnUnimplementedWhenDaemonUDPModeRequested(t *testing.T) {
	err := Daemon(context.Background(), Start, &Options{Mode: config.DaemonUDP, Port: config.DefaultDaemonPort})
	if !errors.Is(err, ErrUDPUnimplemented) {
		t.Fatalf("Daemon() error = %v, want ErrUDPUnimplemented", err)
	}
}
