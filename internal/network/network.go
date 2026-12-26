// Package network is the connection-level transport abstraction: a Transport
// gives a net.Listener and a dialer for one network, and Memory provides the
// in-process network over net.Pipe.
package network

import (
	"context"
	"errors"
	"net"
	"sync"
)

var ErrClosed = errors.New("network: listener closed")

// ErrListenQueueFull reports an in-memory dial when nobody is accepting.
var ErrListenQueueFull = errors.New("network: listener accept queue full")

// Transport opens listeners and connections for one network.
type Transport interface {
	Listen(address string) (net.Listener, error)
	Dial(ctx context.Context, address string) (net.Conn, error)
}

// Memory is an in-process Transport: Listen registers an address and Dial
// creates a net.Pipe, handing the server side to Accept. One actor goroutine
// owns the listener map, so there is no mutex.
type Memory struct {
	ops       chan func()
	listeners map[string]*memoryListener
}

// NewMemory returns an empty in-process network.
func NewMemory() *Memory {
	m := &Memory{ops: make(chan func())}
	go func() {
		for op := range m.ops {
			op()
		}
	}()
	return m
}

func (m *Memory) do(op func()) {
	done := make(chan struct{})
	m.ops <- func() {
		op()
		close(done)
	}
	<-done
}

// Listen registers address and returns its listener.
func (m *Memory) Listen(address string) (net.Listener, error) {
	var (
		listener *memoryListener
		listErr  error
	)
	m.do(func() {
		l, err := m.listen(address)
		if err != nil {
			listErr = err
			return
		}
		listener = l
	})
	if listErr != nil {
		return nil, listErr
	}
	return listener, nil
}

func (m *Memory) listen(address string) (*memoryListener, error) {
	if m.listeners == nil {
		m.listeners = map[string]*memoryListener{}
	}
	if _, exists := m.listeners[address]; exists {
		return nil, errors.New("network: address already listening")
	}
	l := &memoryListener{
		addr:  memoryAddr(address),
		conns: make(chan net.Conn, 16),
		done:  make(chan struct{}),
		mem:   m,
	}
	m.listeners[address] = l
	return l, nil
}

// Dial connects to a listener on address.
func (m *Memory) Dial(ctx context.Context, address string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var (
		conn    net.Conn
		dialErr error
	)
	m.do(func() {
		conn, dialErr = m.dial(address)
	})
	if dialErr != nil {
		return nil, dialErr
	}
	if err := ctx.Err(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func (m *Memory) dial(address string) (net.Conn, error) {
	l, ok := m.listeners[address]
	if !ok {
		return nil, errors.New("network: no listener on " + address)
	}
	select {
	case <-l.done:
		return nil, ErrClosed
	default:
	}
	server, client := net.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	default:
		_ = server.Close()
		_ = client.Close()
		return nil, ErrListenQueueFull
	}
}

type memoryAddr string

func (a memoryAddr) Network() string { return "memory" }
func (a memoryAddr) String() string  { return string(a) }

type memoryListener struct {
	addr  net.Addr
	conns chan net.Conn
	done  chan struct{}
	mem   *Memory
	once  sync.Once
}

func (l *memoryListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.done:
		return nil, ErrClosed
	}
}

func (l *memoryListener) Close() error {
	l.once.Do(func() {
		close(l.done)
		l.mem.do(func() {
			if current := l.mem.listeners[l.addr.String()]; current == l {
				delete(l.mem.listeners, l.addr.String())
			}
		})
	})
	return nil
}

func (l *memoryListener) Addr() net.Addr { return l.addr }
