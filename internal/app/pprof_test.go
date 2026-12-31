package app

import (
	"net"
	"net/http"
	"strconv"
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
