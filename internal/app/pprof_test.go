package app

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestShouldStartPprofOnLoopbackWhenPortGiven(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	stop, err := startPprof(port)
	if err != nil {
		t.Fatalf("startPprof error: %v", err)
	}
	defer stop()

	resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/debug/pprof/")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

func TestShouldNoopPprofWhenPortZero(t *testing.T) {
	stop, err := startPprof(0)
	if err != nil {
		t.Fatalf("startPprof(0) error: %v", err)
	}
	stop()
}

func TestShouldFormatDaemonPprofArgWithEquals(t *testing.T) {
	if got := daemonPprofArgs(0); got != nil {
		t.Errorf("daemonPprofArgs(0) = %q, want nil", got)
	}
	got := daemonPprofArgs(6061)
	if len(got) != 1 || got[0] != "--debug-pprof=6061" {
		t.Errorf("daemonPprofArgs(6061) = %q, want [--debug-pprof=6061]", got)
	}
}

func TestShouldValidateDaemonDebugPprofPort(t *testing.T) {
	if _, err := daemonDefaults(&DaemonOptions{DebugPprof: 70000}); err == nil {
		t.Error("daemonDefaults(70000) error = nil, want invalid port")
	}
	got, err := daemonDefaults(&DaemonOptions{DebugPprof: 6061})
	if err != nil {
		t.Fatalf("daemonDefaults(6061) error: %v", err)
	}
	if got.DebugPprof != 6061 {
		t.Errorf("DebugPprof = %d, want 6061", got.DebugPprof)
	}
}

func TestShouldProcessStartArgsIncludePprofWhenRequested(t *testing.T) {
	args := []string{"daemon", DaemonServe}
	args = append(args, daemonPprofArgs(6061)...)
	if !strings.Contains(strings.Join(args, " "), "--debug-pprof=6061") {
		t.Errorf("args = %q, want --debug-pprof=6061", args)
	}
}
