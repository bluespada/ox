package pprof

import (
	"net"
	"net/http"
	"strconv"
	"testing"
)

func TestShouldServePprofIndexWhenStarted(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	stop, err := Start(port)
	if err != nil {
		t.Fatalf("Start: %v", err)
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

func TestShouldRejectOutOfRangePort(t *testing.T) {
	if _, err := Start(0); err == nil {
		t.Error("Start(0) = nil error, want error")
	}
}
