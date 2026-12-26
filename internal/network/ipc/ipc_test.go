package ipc

import (
	"context"
	"net"
	"testing"

	"github.com/bluespada/ox/internal/util/resolve"
)

func TestShouldListenAndDialResolverSocket(t *testing.T) {
	runtime := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtime)
	r, err := resolve.New(t.TempDir())
	if err != nil {
		t.Fatalf("resolve.New error: %v", err)
	}
	tr := New(r)
	l, err := tr.Listen("")
	if err != nil {
		t.Fatalf("Listen error: %v", err)
	}
	defer func() { _ = l.Close() }()

	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := l.Accept()
		if err == nil {
			accepted <- conn
		}
	}()
	conn, err := tr.Dial(context.Background(), "")
	if err != nil {
		t.Fatalf("Dial error: %v", err)
	}
	defer func() { _ = conn.Close() }()
	server := <-accepted
	defer func() { _ = server.Close() }()
	if want := r.Socket(); server.LocalAddr().String() != want {
		t.Errorf("server LocalAddr = %q, want %q", server.LocalAddr().String(), want)
	}
}

func TestShouldRejectListenWhenSocketAlreadyListening(t *testing.T) {
	runtime := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", runtime)
	r, err := resolve.New(t.TempDir())
	if err != nil {
		t.Fatalf("resolve.New error: %v", err)
	}
	tr := New(r)
	l, err := tr.Listen("")
	if err != nil {
		t.Fatalf("Listen error: %v", err)
	}
	defer func() { _ = l.Close() }()
	if _, err := tr.Listen(""); err == nil {
		t.Fatal("second Listen error = nil, want error")
	}
}
