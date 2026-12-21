package runtime

import (
	"errors"
	"fmt"

	"github.com/bluespada/qjs"
)

// ErrClosed reports a call on a closed runtime.
var ErrClosed = errors.New("runtime: closed")

// Runtime is one isolated QuickJS instance. It is not safe for concurrent use.
type Runtime struct {
	rt             *qjs.Runtime
	maxOutputChars int
}

// New starts one QuickJS runtime from options.
func New(options *Options) (*Runtime, error) {
	opts := options.withDefaults()
	rt, err := qjs.New(opts.qjsOption())
	if err != nil {
		return nil, fmt.Errorf("runtime: create: %w", err)
	}
	return &Runtime{rt: rt, maxOutputChars: opts.MaxOutputChars}, nil
}

// Eval executes source as a global script with top-level await enabled and
// returns the completion value rendered as text: strings verbatim, other
// values as JSON, and nothing for undefined or null.
func (r *Runtime) Eval(file, source string) (string, error) {
	if r == nil || r.rt == nil {
		return "", ErrClosed
	}
	value, err := r.rt.Context().Eval(file, qjs.Code(source), qjs.FlagAsync())
	if err != nil {
		return "", fmt.Errorf("runtime: eval %s: %w", file, err)
	}
	if value == nil {
		return "", nil
	}
	defer value.Free()
	if value.IsUndefined() || value.IsNull() {
		return "", nil
	}
	if value.IsString() {
		return value.String(), nil
	}
	rendered, err := value.JSONStringify()
	if err != nil {
		return "", fmt.Errorf("runtime: encode result of %s: %w", file, err)
	}
	return rendered, nil
}

// Close releases the runtime. It is idempotent.
func (r *Runtime) Close() {
	if r == nil || r.rt == nil {
		return
	}
	r.rt.Close()
	r.rt = nil
}
