package logger

import (
	"io"
	"log"
	"os"
	"testing"

	ctrlog "github.com/containerd/log"
)

func TestShouldParseLogLevels(t *testing.T) {
	cases := map[string]Level{
		"debug":   LevelDebug,
		"INFO":    LevelInfo,
		"warn":    LevelWarn,
		"warning": LevelWarn,
		"error":   LevelError,
	}
	for input, want := range cases {
		got, err := ParseLevel(input)
		if err != nil || got != want {
			t.Fatalf("ParseLevel(%q) = %v, %v; want %v", input, got, err, want)
		}
	}
	if _, err := ParseLevel("trace"); err == nil {
		t.Fatal("ParseLevel(trace) error = nil, want invalid level")
	}
}

func TestShouldFilterByConfiguredLevel(t *testing.T) {
	previous := GetLevel()
	t.Cleanup(func() { SetLevel(previous) })
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	var levels []string
	stop := Observe(func(level, _, _ string) { levels = append(levels, level) })
	defer stop()

	SetLevel(LevelInfo)
	scope := NewScope("test/filter")
	scope.Debugf("hidden")
	scope.Infof("shown")
	scope.Warnf("shown")
	if len(levels) != 2 || levels[0] != "INFO" || levels[1] != "WARN" {
		t.Fatalf("observed levels = %v, want INFO and WARN", levels)
	}
	if err := SetLevelString("error"); err != nil {
		t.Fatalf("SetLevelString(error) = %v", err)
	}
	scope.Warnf("hidden")
	scope.Errorf("shown")
	if len(levels) != 3 || levels[2] != "ERROR" {
		t.Fatalf("observed levels = %v, want one more ERROR", levels)
	}
}

func TestShouldRouteTTRPCLogsThroughOxLogger(t *testing.T) {
	previous := GetLevel()
	t.Cleanup(func() { SetLevel(previous) })
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	var got []string
	stop := Observe(func(level, scope, message string) {
		if scope == "ttrpc" {
			got = append(got, level+" "+message)
		}
	})
	defer stop()

	SetLevel(LevelWarn)
	ctrlog.L.WithField("stream", 49).Error("ttrpc: received message on inactive stream")
	ctrlog.L.Info("ttrpc: hidden info")
	want := "ERROR ttrpc: received message on inactive stream stream=49"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("observed ttrpc logs = %q, want [%q]", got, want)
	}
}
