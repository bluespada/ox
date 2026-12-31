package auth

import (
	"errors"
	"testing"
	"time"
)

func newSilentBackend(timeout time.Duration) keyringBackend {
	return keyringBackend{timeout: timeout, silent: make(chan struct{}, 1)}
}

func TestShouldTimeOutReadOnSilentDaemon(t *testing.T) {
	b := newSilentBackend(20 * time.Millisecond)
	blocked := make(chan struct{})
	defer close(blocked)
	start := time.Now()
	_, err := b.read(func() (string, error) {
		<-blocked
		return "", nil
	})
	if !errors.Is(err, ErrKeyringTimeout) {
		t.Fatalf("read = %v, want ErrKeyringTimeout", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("read was not bounded by the deadline")
	}
}

func TestShouldLatchAfterFirstTimeout(t *testing.T) {
	b := newSilentBackend(10 * time.Millisecond)
	blocked := make(chan struct{})
	defer close(blocked)
	op := func() (string, error) {
		<-blocked
		return "", nil
	}
	if _, err := b.read(op); !errors.Is(err, ErrKeyringTimeout) {
		t.Fatalf("first read = %v", err)
	}
	start := time.Now()
	if _, err := b.read(op); !errors.Is(err, ErrKeyringTimeout) {
		t.Fatalf("second read = %v", err)
	}
	if time.Since(start) > 5*time.Millisecond {
		t.Fatal("second read waited; latch must answer immediately")
	}
}

func TestShouldAttemptWritesAfterLatch(t *testing.T) {
	b := newSilentBackend(10 * time.Millisecond)
	blocked := make(chan struct{})
	defer close(blocked)
	if _, err := b.read(func() (string, error) { <-blocked; return "", nil }); !errors.Is(err, ErrKeyringTimeout) {
		t.Fatalf("read = %v", err)
	}
	if err := b.write(func() error { return nil }); err != nil {
		t.Fatalf("write after latch = %v, want attempted", err)
	}
}

func TestShouldClassifyTimeoutKeepingDeadline(t *testing.T) {
	b := newSilentBackend(30 * time.Second)
	timeout := b.timeoutErr()
	if got := classifyKeyringErr(timeout).Error(); got != timeout.Error() {
		t.Fatalf("classify(timeout) = %q", got)
	}
	if got := classifyKeyringErr(errors.New("dbus: no daemon")).Error(); got != "keyring unavailable: dbus: no daemon" {
		t.Fatalf("classify(other) = %q", got)
	}
}
