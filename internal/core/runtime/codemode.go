// Package runtime hosts the codemode tool executed by the embedded QuickJS runtime.
package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/bluespada/qjs"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
	schematools "github.com/bluespada/ox/internal/schema/tools"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tools"
)

// CodemodeName is the sole model-facing tool name.
// CodemodeCall is the codemode call signature shown in the system prompt.
// CodemodeDescription is the model-facing codemode description.
const (
	CodemodeName        = "codemode"
	CodemodeCall        = "codemode({code, status, timeoutMs?})"
	CodemodeDescription = "Execute JavaScript in an isolated QuickJS VM and return the script's completion value. Strings return verbatim, other values as JSON, and undefined or null return empty. Tool functions are async and return promises; await them. The VM is reused across codemode calls in the same turn, so top-level variables persist until the turn ends; redeclaring a top-level const or let in a later call is a SyntaxError."
)

// codemodeParameters is the JSON Schema advertised for codemode arguments.
const codemodeParameters = `{
  "type": "object",
  "properties": {
    "code": {"type": "string", "description": "JavaScript source evaluated as a global script in the QuickJS VM."},
    "status": {"type": "string", "description": "Short status describing what the code does."},
    "timeoutMs": {"type": "integer", "minimum": 0, "description": "Optional timeout in milliseconds. Omit to use the configured limit."}
  },
  "required": ["code", "status"]
}`

type codemodeArguments struct {
	Code      string `json:"code"`
	Status    string `json:"status"`
	TimeoutMs int    `json:"timeoutMs"`
}

// ErrInvalidToolArguments reports codemode arguments that are malformed or miss required fields.
var ErrInvalidToolArguments = errors.New("runtime: invalid tool arguments")

// CodemodeTool is the codemode model tool.
type CodemodeTool struct {
	options    Options
	out        io.Writer
	registry   *ToolRegistry
	middleware *ToolMiddleware

	mu       sync.Mutex
	cancel   context.CancelFunc
	callCtx  context.Context
	tool     string
	closed   bool
	run      sync.Mutex
	rt       *Runtime
	rtCancel context.CancelFunc
	unsub    func()
}

// NewCodemodeTool builds the codemode tool running code with options. Every
// tool is bound as an async global function inside the VM, and the built-in
// tools_search opcode is always added to the registry. The VM is created on
// the first call and reused by later calls so top-level state persists across
// calls; Close releases it. When options carries a bus, the tool emits
// lifecycle events and cancels the running codemode call on an
// events.EventToolCancel signal.
func NewCodemodeTool(options *Options, out io.Writer, list ...tools.Tool) *CodemodeTool {
	registry := NewToolRegistry()
	for _, tool := range list {
		registry.Register(tool)
	}
	registry.Register(&toolsSearchTool{registry: registry})
	middleware := NewToolMiddleware()
	if options.Middleware != nil {
		middleware.hooks = append(middleware.hooks, options.Middleware.hooks...)
	}
	if options.Bus != nil {
		middleware.Use(ToolEventHooks(options.Bus))
	}
	codemode := &CodemodeTool{options: *options, out: out, registry: registry, middleware: middleware}
	if options.Bus != nil {
		if remove, err := options.Bus.Subscribe(events.EventToolCancel, func(_ context.Context, signal payload.ToolCancelPayload) {
			codemode.cancelCurrent(signal)
		}); err == nil {
			codemode.unsub = remove
		}
	}
	return codemode
}

func (t *CodemodeTool) setCall(ctx context.Context, cancel context.CancelFunc) {
	t.mu.Lock()
	t.cancel = cancel
	t.callCtx = ctx
	t.tool = ""
	t.mu.Unlock()
}

func (t *CodemodeTool) clearCall() {
	t.mu.Lock()
	t.cancel = nil
	t.callCtx = nil
	t.tool = ""
	t.mu.Unlock()
}

// activeContext returns the context of the codemode call currently running on
// the VM, or fallback when no call is active. Opcodes bound once per VM read
// it on every invocation so a tool function saved across calls sees the
// current call's context instead of the one that created it.
func (t *CodemodeTool) activeContext(fallback context.Context) context.Context {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.callCtx != nil {
		return t.callCtx
	}
	return fallback
}

func (t *CodemodeTool) setCurrentTool(name string) {
	t.mu.Lock()
	t.tool = name
	t.mu.Unlock()
}

func (t *CodemodeTool) cancelCurrent(signal payload.ToolCancelPayload) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cancel == nil {
		return
	}
	if signal.Name != "" && signal.Name != t.tool {
		return
	}
	t.cancel()
}

// Close releases the VM held by the tool. It waits for a running Call to
// finish and is safe to call more than once; later calls fail with ErrClosed.
func (t *CodemodeTool) Close() {
	t.run.Lock()
	defer t.run.Unlock()
	t.mu.Lock()
	t.closed = true
	rt, rtCancel := t.rt, t.rtCancel
	t.rt, t.rtCancel = nil, nil
	unsub := t.unsub
	t.unsub = nil
	t.mu.Unlock()
	if unsub != nil {
		unsub()
	}
	if rtCancel != nil {
		rtCancel()
	}
	if rt != nil {
		rt.Close()
	}
}

// takeRuntime returns the VM reused across calls, creating it on first use.
// The VM outlives the request that created it, so its context is cancelled
// only by Close or dropRuntime.
func (t *CodemodeTool) takeRuntime(options Options) (*Runtime, context.CancelFunc, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.rt != nil {
		return t.rt, t.rtCancel, nil
	}
	rtCtx, rtCancel := context.WithCancel(context.Background())
	options.Context = rtCtx
	rt, err := New(&options)
	if err != nil {
		rtCancel()
		return nil, nil, err
	}
	if err := rt.bindTools(func() context.Context { return t.activeContext(context.Background()) }, t.registry, t.middleware, t.setCurrentTool); err != nil {
		rt.Close()
		rtCancel()
		return nil, nil, err
	}
	t.rt, t.rtCancel = rt, rtCancel
	return rt, rtCancel, nil
}

// dropRuntime discards the reused VM after cancellation or poisoning so the
// next call starts with a fresh one.
func (t *CodemodeTool) dropRuntime(rt *Runtime, rtCancel context.CancelFunc) {
	t.mu.Lock()
	if t.rt == rt {
		t.rt, t.rtCancel = nil, nil
	}
	t.mu.Unlock()
	if rt != nil {
		rt.Close()
	}
	if rtCancel != nil {
		rtCancel()
	}
}

// Definition returns the codemode tool schema.
func (t *CodemodeTool) Definition() transport.Tool {
	return transport.Tool{
		Name:        CodemodeName,
		Description: CodemodeDescription,
		Parameters:  json.RawMessage(codemodeParameters),
	}
}

// Call prints the arguments, validates them, and evaluates the code in the
// tool's reused VM bounded by the call timeout and context.
func (t *CodemodeTool) Call(ctx context.Context, arguments json.RawMessage) (string, error) {
	t.run.Lock()
	defer t.run.Unlock()
	t.mu.Lock()
	closed := t.closed
	t.mu.Unlock()
	if closed {
		return "", ErrClosed
	}
	if t.out != nil {
		if _, err := fmt.Fprintf(t.out, "%s: %s\n", CodemodeName, arguments); err != nil {
			return "", err
		}
	}
	var args codemodeArguments
	if err := json.Unmarshal(arguments, &args); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidToolArguments, err)
	}
	if args.Code == "" {
		return "", fmt.Errorf("%w: code is required", ErrInvalidToolArguments)
	}
	if args.Status == "" {
		return "", fmt.Errorf("%w: status is required", ErrInvalidToolArguments)
	}
	if args.TimeoutMs < 0 {
		return "", fmt.Errorf("%w: timeoutMs must be non-negative", ErrInvalidToolArguments)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	options := t.options
	rt, rtCancel, err := t.takeRuntime(options)
	if err != nil {
		return "", err
	}
	runCtx, cancel := context.WithCancel(ctx)
	if args.TimeoutMs > 0 {
		cancel()
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(args.TimeoutMs)*time.Millisecond)
	}
	defer cancel()
	t.setCall(runCtx, cancel)
	defer t.clearCall()
	// qjs only checks the VM's own context for interruption, so ending this
	// call cancels the VM: a busy loop stops and the next call starts fresh.
	stop := context.AfterFunc(runCtx, rtCancel)
	defer stop()
	result, err := rt.Eval("codemode.js", args.Code)
	if err != nil && args.TimeoutMs > 0 && errors.Is(runCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		err = fmt.Errorf("JavaScript execution exceeded %dms: %w", args.TimeoutMs, qjs.ErrExecutionTimeout)
	}
	if runCtx.Err() != nil || errors.Is(err, qjs.ErrRuntimePoisoned) || errors.Is(err, qjs.ErrWasmTrap) {
		t.dropRuntime(rt, rtCancel)
	}
	return result, err
}

// bindTools registers each tool as an async global function taking its
// parameters positionally. The JS side receives a Promise for every call;
// arguments arrive as JSON values and are passed to Call as a JSON object
// keyed by parameter name. The result is resolved with a string, undefined, or
// a converted object, and a Go error rejects the promise. callCtx returns the
// context of the codemode call invoking the function, looked up per call so a
// function saved in the reused VM sees the current call's context.
func (r *Runtime) bindTools(
	callCtx func() context.Context,
	registry *ToolRegistry,
	middleware *ToolMiddleware,
	onStart func(name string),
) error {
	for _, tool := range registry.List() {
		definition := tool.Definition()
		if err := ValidateTool(definition); err != nil {
			return err
		}
		if strings.Contains(definition.Name, ".") {
			return newError(ErrInvalidTool, msgOpcodeDot, definition.Name)
		}
		bound := tool
		r.rt.Context().SetAsyncFunc(definition.Name, func(this *qjs.This) {
			jsArgs := this.Args()
			arguments, err := opcodeArguments(definition, jsArgs)
			for _, arg := range jsArgs {
				if arg != nil {
					arg.Free()
				}
			}
			if err != nil {
				rejectPromise(this, err)
				return
			}
			call := &ToolCall{Name: definition.Name, Arguments: arguments}
			if onStart != nil {
				onStart(definition.Name)
			}
			ctx := callCtx()
			// Run the tool on its own goroutine so a blocked tool cannot hold
			// the VM call open: when ctx ends the promise rejects and Eval
			// unwinds while the tool finishes on its own.
			type outcome struct {
				result any
				err    error
			}
			done := make(chan outcome, 1)
			go func() {
				var out outcome
				out.err = middleware.Run(ctx, call, func(callCtx context.Context) error {
					value, err := bound.Call(callCtx, arguments)
					if err != nil {
						return err
					}
					out.result = value
					call.Result = value
					return nil
				})
				done <- out
			}()
			var out outcome
			select {
			case out = <-done:
			case <-ctx.Done():
				out.err = ctx.Err()
			}
			if out.err != nil {
				rejectPromise(this, out.err)
				return
			}
			value, err := opcodeResult(this.Context(), out.result)
			if err != nil {
				rejectPromise(this, err)
				return
			}
			_ = this.Promise().Resolve(value)
			value.Free()
		})
	}
	return nil
}

func rejectPromise(this *qjs.This, err error) {
	value := this.Context().NewError(err)
	_ = this.Promise().Reject(value)
	value.Free()
}

func opcodeResult(ctx *qjs.Context, result any) (*qjs.Value, error) {
	if result == nil {
		return ctx.NewUndefined(), nil
	}
	if text, ok := result.(string); ok {
		return ctx.NewString(text), nil
	}
	switch proxy := result.(type) {
	case schemaruntime.ProxyValue:
		return ctx.NewProxyValue(proxy.Value), nil
	case *schemaruntime.ProxyValue:
		if proxy == nil {
			return ctx.NewUndefined(), nil
		}
		return ctx.NewProxyValue(proxy.Value), nil
	}
	return qjs.ToJsValue(ctx, result)
}

func opcodeArguments(definition schematools.Tool, jsArgs []*qjs.Value) (json.RawMessage, error) {
	names := make(map[string]struct{}, len(definition.Parameters))
	for _, parameter := range definition.Parameters {
		names[parameter.Name] = struct{}{}
	}
	values := make(map[string]any, len(definition.Parameters))
	for index, parameter := range definition.Parameters {
		if index >= len(jsArgs) {
			break
		}
		value := jsArgs[index]
		if value == nil || value.IsUndefined() {
			continue
		}
		rendered, err := value.JSONStringify()
		if err != nil {
			return nil, fmt.Errorf("runtime: encode argument %s: %w", parameter.Name, err)
		}
		var decoded any
		if err := json.Unmarshal([]byte(rendered), &decoded); err != nil {
			return nil, fmt.Errorf("runtime: decode argument %s: %w", parameter.Name, err)
		}
		if object, ok := decoded.(map[string]any); ok && !acceptsObject(parameter.Value.Kind) {
			if mergeNamedArguments(values, object, names) {
				continue
			}
		}
		values[parameter.Name] = decoded
	}
	return json.Marshal(values)
}

// mergeNamedArguments copies object keys that match parameter names into the
// named argument map. It reports whether any key matched.
func mergeNamedArguments(values, object map[string]any, names map[string]struct{}) bool {
	matched := false
	for key, item := range object {
		if _, ok := names[key]; ok {
			values[key] = item
			matched = true
		}
	}
	return matched
}

func acceptsObject(kind schemaruntime.Kind) bool {
	switch kind {
	case schemaruntime.KindObject, schemaruntime.KindMap, schemaruntime.KindAny:
		return true
	default:
		return false
	}
}
