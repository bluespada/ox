package network

import (
	"context"
	"testing"
	"time"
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

	if err := srv.Shutdown(nil); err != nil {
		t.Fatalf("Shutdown(nil) error = %v", err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Serve did not return after Shutdown")
	}
}
