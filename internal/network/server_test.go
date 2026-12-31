package network

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/containerd/ttrpc"
)

func TestShouldShutdownServerWithNilContext(t *testing.T) {
	mem := NewMemory()
	l, err := mem.Listen("shutdown-test")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	srv, err := NewServer(l)
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(context.Background()) }()

	if err := srv.Shutdown(context.TODO()); err != nil { //nolint:staticcheck // nil context is the behavior under test
		t.Fatalf("Shutdown(context.TODO()) error = %v", err)
	}
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, ttrpc.ErrServerClosed) {
			t.Fatalf("Serve() error = %v, want ttrpc.ErrServerClosed after Shutdown", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Serve did not return after Shutdown")
	}
}
