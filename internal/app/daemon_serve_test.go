package app

import (
	"context"
	"net"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/util/resolve"
)

func TestShouldServeDaemonUntilContextCanceled(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	resolver, err := resolve.Default()
	if err != nil {
		t.Fatalf("resolve.Default error: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveDaemon(ctx, &DaemonOptions{Mode: config.DaemonIPC}) }()

	deadline := time.Now().Add(2 * time.Second)
	for pingDaemon(ctx, resolver) != nil {
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("daemon did not start serving")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(resolver.PIDFile()); err != nil {
		cancel()
		t.Fatalf("pid file missing while serving: %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("serveDaemon error: %v", err)
	}
	if err := pingDaemon(context.Background(), resolver); err == nil {
		t.Fatal("daemon still accepts after shutdown")
	}
	if _, err := os.Stat(resolver.PIDFile()); !os.IsNotExist(err) {
		t.Errorf("pid file still exists after shutdown: %v", err)
	}
}
func TestShouldServePprofWhenDaemonRequestsPort(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	done := make(chan error, 1)
	go func() { done <- serveDaemon(ctx, &DaemonOptions{Mode: config.DaemonIPC, DebugPprof: port}) }()
	url := "http://127.0.0.1:" + strconv.Itoa(port) + "/debug/pprof/"
	deadline := time.Now().Add(2 * time.Second)
	for {
		resp, err := http.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("daemon pprof did not answer at %s", url)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("serveDaemon error: %v", err)
	}
}
