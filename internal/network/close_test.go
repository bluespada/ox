package network

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestShouldCloseListenersAndRejectOpsWhenMemoryCloses(t *testing.T) {
	mem := NewMemory()
	l, err := mem.Listen("close-test")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	mem.Close()
	accepted := make(chan error, 1)
	go func() {
		_, err := l.Accept()
		accepted <- err
	}()
	select {
	case err := <-accepted:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("Accept() error = %v, want ErrClosed", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Accept did not return after Close")
	}
	if _, err := mem.Listen("after-close"); !errors.Is(err, ErrClosed) {
		t.Fatalf("Listen() after Close error = %v, want ErrClosed", err)
	}
	if _, err := mem.Dial(context.Background(), "close-test"); !errors.Is(err, ErrClosed) {
		t.Fatalf("Dial() after Close error = %v, want ErrClosed", err)
	}
	mem.Close()
}
