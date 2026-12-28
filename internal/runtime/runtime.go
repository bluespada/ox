package runtime

import (
	"errors"
	"fmt"
	"strings"

	"github.com/bluespada/qjs"

	"github.com/bluespada/ox/internal/logger"
)

var logScope = logger.NewScope("runtime")

// ErrClosed reports a call on a closed runtime.
var ErrClosed = errors.New("runtime: closed")

// Runtime is one isolated QuickJS instance. It is not safe for concurrent use.
type Runtime struct {
	rt *qjs.Runtime
}

// New starts one QuickJS runtime from options.
func New(options *Options) (*Runtime, error) {
	opts := options.withDefaults()
	rt, err := qjs.New(opts.qjsOption())
	if err != nil {
		logScope.Errorf("create failed: %v", err)
		return nil, fmt.Errorf("runtime: create: %w", err)
	}
	logScope.Infof("created runtime")
	return &Runtime{rt: rt}, nil
}

// Eval executes source as a global script with top-level await enabled and
// returns the completion value rendered as text: strings verbatim, other
// values as JSON, and nothing for undefined or null. The source runs inside
// a block, so top-level const and let are local to this call and a later call
// may declare the same name again; only globalThis persists across calls. A
// top-level return is accepted by evaluating source inside an awaited async
// function, so the script behaves like the body of a function.
func (r *Runtime) Eval(file, source string) (string, error) {
	if r == nil || r.rt == nil {
		return "", ErrClosed
	}
	value, err := r.rt.Context().Eval(file, qjs.Code("{\n"+source+"\n}"), qjs.FlagAsync())
	if err != nil {
		if !strings.Contains(err.Error(), msgReturnNotInFunction) {
			return "", fmt.Errorf("runtime: eval %s: %w", file, err)
		}
		wrapped := "await (async () => {\n" + source + "\n})()"
		value, err = r.rt.Context().Eval(file, qjs.Code(wrapped), qjs.FlagAsync())
		if err != nil {
			return "", fmt.Errorf("runtime: eval %s: %w", file, err)
		}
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
	logScope.Infof("closed runtime")
}
