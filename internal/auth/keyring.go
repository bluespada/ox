package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/zalando/go-keyring"
)

// KeyringTimeout bounds one OS keyring call. go-keyring speaks D-Bus with no
// deadline of its own, so a session bus that accepts the connection while
// org.freedesktop.secrets never answers holds the call forever: the resolver
// then never reaches the environment or the file tier, and the run stalls with
// nothing to show. Five seconds is ample for a daemon that is merely cold and
// short enough that a wedged one costs one stall instead of a hung run.
const KeyringTimeout = 5 * time.Second

// ErrKeyringTimeout reports a keyring call that outlived its deadline. Resolve
// reads it as absence and falls through to the next tier, the way it reads a
// missing daemon.
var ErrKeyringTimeout = errors.New("keyring did not answer")

// keyringAnswer is what one bounded call carries back from its goroutine.
type keyringAnswer[T any] struct {
	value T
	err   error
}

// keyringBackend is the production Backend on go-keyring.
//
// silent latches the first read timeout. A wedged daemon does not answer the
// next read either, so without the latch every provider lookup in the run would
// pay a full deadline. The latch is one published fact and costs no lock; it
// short-circuits reads only, because a write is an explicit operator command
// that must still reach a daemon which has recovered since that timeout.
type keyringBackend struct {
	timeout time.Duration
	silent  chan struct{}
}

// deadline is the timeout this backend applies: its own field when set, so a
// test drives a short one, and the package default otherwise.
func (b keyringBackend) deadline() time.Duration {
	if b.timeout > 0 {
		return b.timeout
	}
	return KeyringTimeout
}

// timeoutErr words the timeout with the deadline that ended the wait.
func (b keyringBackend) timeoutErr() error {
	return fmt.Errorf("%w within %s", ErrKeyringTimeout, b.deadline())
}

// latched reports whether an earlier read already outlived the deadline. A
// backend built without a latch never reports one, which keeps the zero value
// usable.
func (b keyringBackend) latched() bool {
	select {
	case <-b.silent:
		return true
	default:
		return false
	}
}

// latch records that the keyring stopped answering. A send into the size-one
// channel publishes that fact once however many readers race to report it.
func (b keyringBackend) latch() {
	select {
	case b.silent <- struct{}{}:
	default:
	}
}

func (b keyringBackend) Get(service, user string) (string, error) {
	return b.read(func() (string, error) { return keyring.Get(service, user) })
}

// read runs one lookup under the deadline and latches the backend silent when
// it does not answer, so the rest of the run stops paying the deadline for a
// daemon that is gone.
func (b keyringBackend) read(op func() (string, error)) (string, error) {
	if b.latched() {
		return "", b.timeoutErr()
	}
	value, err := bounded(b, op)
	if errors.Is(err, ErrKeyringTimeout) {
		b.latch()
	}
	return value, err
}

func (b keyringBackend) Set(service, user, password string) error {
	return b.write(func() error { return keyring.Set(service, user, password) })
}

func (b keyringBackend) Delete(service, user string) error {
	return b.write(func() error { return keyring.Delete(service, user) })
}

// write runs one mutating operation under the deadline.
//
// It ignores the read latch on purpose. Storing or deleting a credential is an
// explicit operator command, and a daemon that was wedged during one read may
// well have recovered by the time they run it; answering that command from a
// latch would report a timeout for a keyring that is working again.
func (b keyringBackend) write(op func() error) error {
	_, err := bounded(b, func() (struct{}, error) { return struct{}{}, op() })
	return err
}

func DefaultBackend() Backend {
	return keyringBackend{silent: make(chan struct{}, 1)}
}

// bounded runs one keyring operation under b's deadline and reports
// ErrKeyringTimeout when the answer does not arrive in time.
//
// go-keyring takes no context and offers no way to cancel a call, so the
// deadline is a wait rather than a cancellation: the operation runs in its own
// goroutine, which is the one thing this package cannot do on its own
// goroutine because the runtime gives it no other way to stop waiting. The
// answer channel is buffered so that goroutine still exits when a daemon
// answers after the caller gave up; a daemon that never answers leaves it
// parked on the D-Bus read, which the read latch bounds to one per resolver.
func bounded[T any](b keyringBackend, op func() (T, error)) (T, error) {
	var zero T
	answers := make(chan keyringAnswer[T], 1)
	go func() {
		value, err := op()
		answers <- keyringAnswer[T]{value: value, err: err}
	}()
	timer := time.NewTimer(b.deadline())
	defer timer.Stop()
	select {
	case answer := <-answers:
		return answer.value, answer.err
	case <-timer.C:
		return zero, b.timeoutErr()
	}
}

// classifyKeyringErr maps a keyring failure to a stable message so headless
// Linux without dbus falls back to env without error text leaking internals.
// A timeout keeps its own wording, because the deadline is the part an operator
// can act on.
func classifyKeyringErr(err error) error {
	if errors.Is(err, ErrKeyringTimeout) {
		return err
	}
	msg := err.Error()
	switch msg {
	case "":
		return fmt.Errorf("keyring unavailable")
	default:
		return fmt.Errorf("keyring unavailable: %s", msg)
	}
}
