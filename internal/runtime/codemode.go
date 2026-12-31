// Package runtime hosts the codemode tool executed by the embedded QuickJS runtime.
package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bluespada/qjs"

	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

var codemodeLog = logger.NewScope("runtime/codemode")

// CodemodeName is the sole model-facing tool name.
// CodemodeCall is the codemode call signature shown in the system prompt.
// CodemodeDescription is the model-facing codemode description.
const (
	CodemodeName        = "codemode"
	CodemodeCall        = "codemode({code, status, timeoutMs?})"
	CodemodeDescription = "Execute JavaScript in an isolated QuickJS VM. The script must return an object: the tool result is {result: <the returned object>, calls: [<each nested tool call with its arguments, result, error, and duration>]}. A script that finishes without returning an object fails. This is the only direct tool call. Functions listed under <available-function-call> are async globals inside this VM, called from code with await. The script supports top-level await, const and let stay local to one call, and globalThis (or var) persists across calls until the turn ends or a timeout resets the VM."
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

// ErrResultNotObject reports a codemode script that finished without returning
// an object.
var ErrResultNotObject = errors.New("runtime: codemode script must return an object")

// CodemodeTool is the codemode model tool.
//
// The call state is an immutable callState published through an atomic
// pointer: the worker goroutine replaces it on each call, and a cancel signal
// or a bound opcode reads the current one with no lock.
type CodemodeTool struct {
	options    Options
	out        io.Writer
	registry   *FunctionRegistry
	middleware *ToolMiddleware

	run    chan struct{}
	state  atomic.Pointer[callState]
	vm     atomic.Pointer[vmState]
	closed atomic.Bool
}

// callState is the state of one running codemode call: the context, the
// cancel func that ends it, the output budget shared by its tool calls, and
// the bound opcode currently running.
type callState struct {
	ctx    context.Context
	cancel context.CancelFunc
	budget *OutputBudget
	tool   atomic.Pointer[string]
	// calls records each nested tool call the script made, in the order it
	// started them. The worker goroutine that runs the script appends, so the
	// slice needs no lock.
	calls []CallRecord
}

// CallRecord is one nested tool call a codemode script ran, kept in the
// result details so a replayed transcript shows what the script did.
type CallRecord struct {
	// Name is the tool name.
	Name string `json:"name"`
	// Arguments is the JSON arguments the call received.
	Arguments json.RawMessage `json:"arguments,omitempty"`
	// Result is the result text the call returned.
	Result string `json:"result,omitempty"`
	// Error is the error text when the call failed.
	Error string `json:"error,omitempty"`
	// Canceled reports that the call stopped because its context ended.
	Canceled bool `json:"canceled,omitempty"`
	// DurationMs is how long the call ran.
	DurationMs int64 `json:"durationMs,omitempty"`
}

// CodemodeResult is the value codemode returns to the model: the script's
// object plus the nested calls it made, which the transcript keeps for replay.
type CodemodeResult struct {
	// Result is the script's returned object.
	Result json.RawMessage `json:"result"`
	// Calls are the nested tool calls the script made, in start order.
	Calls []CallRecord `json:"calls,omitempty"`
}

// vmState is the reused QuickJS runtime and the things that release it.
type vmState struct {
	rt       *Runtime
	rtCancel context.CancelFunc
	unsub    func()
}

// NewCodemodeTool builds the codemode tool running code with options. Every
// tool is bound as an async global function inside the VM, and the built-in
// tools_search opcode is always added to the registry. The VM is created on
// the first call and reused by later calls so globalThis state persists across
// calls; Close releases it. When options carries a bus, the tool emits
// lifecycle events and cancels the running codemode call on an
// protocol.TopicToolCancel signal.
func NewCodemodeTool(options *Options, out io.Writer, list ...tools.Function) *CodemodeTool {
	registry := NewFunctionRegistry()
	for _, tool := range list {
		registry.Register(tool)
	}
	registry.Register(&toolsSearchFunction{registry: registry})
	middleware := NewToolMiddleware(toolLogHooks())
	if options.Middleware != nil {
		middleware.hooks = append(middleware.hooks, options.Middleware.hooks...)
	}
	if options.Emitter != nil {
		middleware.Use(ToolEventHooks(options.Emitter))
	}
	codemode := &CodemodeTool{options: *options, out: out, registry: registry, middleware: middleware, run: make(chan struct{}, 1)}
	codemode.run <- struct{}{}
	if options.CancelSignals != nil {
		if remove, err := options.CancelSignals(func(name string) {
			codemode.cancelCurrent(protocol.ToolCancelPayload{Name: name})
		}); err == nil {
			codemode.vm.Store(&vmState{unsub: remove})
		}
	}
	codemodeLog.Infof("init tools=%d emitter=%t", len(registry.List()), options.Emitter != nil)
	return codemode
}

// setCall publishes the state of the running call. The worker goroutine owns
// the pointer, so the store is the only write.
func (t *CodemodeTool) setCall(ctx context.Context, cancel context.CancelFunc, budget *OutputBudget) {
	t.state.Store(&callState{ctx: ctx, cancel: cancel, budget: budget})
}

// activeBudget returns the output budget of the codemode call currently
// running on the VM, or nil when no call is active or the limit is disabled.
func (t *CodemodeTool) activeBudget() *OutputBudget {
	if state := t.state.Load(); state != nil {
		return state.budget
	}
	return nil
}

// clearCall retires the running call. A cancel signal that read the old
// state still holds its own copy and its cancel func stays valid.
func (t *CodemodeTool) clearCall() {
	t.state.Store(nil)
}

// activeContext returns the context of the codemode call currently running on
// the VM, or fallback when no call is active. Opcodes bound once per VM read
// it on every invocation so a tool function saved across calls sees the
// current call's context instead of the one that created it.
func (t *CodemodeTool) activeContext(fallback context.Context) context.Context {
	if state := t.state.Load(); state != nil {
		return state.ctx
	}
	return fallback
}

// recordResultText renders a nested call's result for the transcript: a
// string verbatim, any other value as JSON so a renderer reads the same shape
// the tool returned.
func recordResultText(result any) string {
	if text, ok := result.(string); ok {
		return text
	}
	if result == nil {
		return ""
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return ""
	}
	return string(encoded)
}

// recordCall appends one nested call to the running codemode call. A call
// finishing after the codemode call ended has no state to record into.
func (t *CodemodeTool) recordCall(record CallRecord) {
	if state := t.state.Load(); state != nil {
		state.calls = append(state.calls, record)
	}
}

// takeCalls returns the nested calls recorded for the running call and clears
// them, so the next codemode call starts with an empty log.
func (t *CodemodeTool) takeCalls() []CallRecord {
	state := t.state.Load()
	if state == nil {
		return nil
	}
	calls := state.calls
	state.calls = nil
	return calls
}

func (t *CodemodeTool) setCurrentTool(name string) {
	if state := t.state.Load(); state != nil {
		state.tool.Store(&name)
	}
}

// cancelCurrent cancels the running call when signal names it (or names no
// tool, which cancels any running call). Reading the state pointer is enough:
// a signal racing clearCall sees a stale state whose cancel is already a
// no-op after its context ended.
func (t *CodemodeTool) cancelCurrent(signal protocol.ToolCancelPayload) {
	state := t.state.Load()
	if state == nil || state.cancel == nil {
		return
	}
	if signal.Name != "" {
		tool := state.tool.Load()
		if tool == nil || *tool != signal.Name {
			return
		}
	}
	state.cancel()
}

// Close releases the VM held by the tool. It waits for any running Call to
// finish and is safe to call more than once; later calls fail with ErrClosed.
//
// claimRun takes the one-slot run token so Close cannot interleave with a
// running Call. A closed tool never releases the token, so a second Close
// returns at once and later Calls see closed before they try to claim.
func (t *CodemodeTool) Close() {
	if t.closed.Swap(true) {
		return
	}
	t.claimRun()
	if vm := t.vm.Swap(nil); vm != nil {
		if vm.unsub != nil {
			vm.unsub()
		}
		if vm.rtCancel != nil {
			vm.rtCancel()
		}
		if vm.rt != nil {
			vm.rt.Close()
		}
	}
}

// claimRun takes the run token, blocking until the current Call or Close
// releases it. A closed tool returns immediately without the token.
func (t *CodemodeTool) claimRun() bool {
	if t.closed.Load() {
		return false
	}
	<-t.run
	if t.closed.Load() {
		t.run <- struct{}{}
		return false
	}
	return true
}

// releaseRun returns the run token taken by claimRun.
func (t *CodemodeTool) releaseRun() {
	t.run <- struct{}{}
}

// takeRuntime returns the VM reused across calls, creating it on first use.
// The VM outlives the request that created it, so its context is cancelled
// only by Close or dropRuntime. The caller holds the run token, so no other
// Call can build a runtime at the same time.
func (t *CodemodeTool) takeRuntime(options *Options) (*Runtime, context.CancelFunc, error) {
	if vm := t.vm.Load(); vm != nil && vm.rt != nil {
		return vm.rt, vm.rtCancel, nil
	}
	rtCtx, rtCancel := context.WithCancel(context.Background())
	options.Context = rtCtx
	rt, err := New(options)
	if err != nil {
		rtCancel()
		return nil, nil, err
	}
	if err := rt.bindTools(func() context.Context { return t.activeContext(context.Background()) }, t.registry, t.middleware, t.setCurrentTool, t.activeBudget, t.recordCall); err != nil {
		codemodeLog.Errorf("vm init failed: %v", err)
		rt.Close()
		rtCancel()
		return nil, nil, err
	}
	var unsub func()
	if vm := t.vm.Load(); vm != nil {
		unsub = vm.unsub
	}
	t.vm.Store(&vmState{rt: rt, rtCancel: rtCancel, unsub: unsub})
	codemodeLog.Infof("vm init tools=%d", len(t.registry.List()))
	return rt, rtCancel, nil
}

// dropRuntime discards the reused VM after cancellation or poisoning so the
// next call starts with a fresh one. The caller holds the run token.
func (t *CodemodeTool) dropRuntime(rt *Runtime, rtCancel context.CancelFunc) {
	if vm := t.vm.Load(); vm != nil && vm.rt == rt {
		kept := &vmState{unsub: vm.unsub}
		t.vm.Store(kept)
	}
	if rt != nil {
		codemodeLog.Warnf("vm drop")
		rt.Close()
	}
	if rtCancel != nil {
		rtCancel()
	}
}

// Definition returns the codemode tool schema.
func (t *CodemodeTool) Definition() protocol.ToolDefinition {
	return protocol.ToolDefinition{
		Name:        CodemodeName,
		Description: CodemodeDescription,
		Parameters:  json.RawMessage(codemodeParameters),
	}
}

// Call prints the arguments, validates them, and evaluates the code in the
// tool's reused VM bounded by the call timeout and context.
func (t *CodemodeTool) Call(ctx context.Context, arguments json.RawMessage) (result string, err error) {
	if !t.claimRun() {
		return "", ErrClosed
	}
	defer t.releaseRun()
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
	started := time.Now()
	codemodeLog.Infof("call start status=%q code=%d bytes timeout=%dms", args.Status, len(args.Code), args.TimeoutMs)
	defer func() {
		if err != nil {
			codemodeLog.Warnf("call failed status=%q duration=%s err=%v", args.Status, time.Since(started).Round(time.Millisecond), err)
			return
		}
		codemodeLog.Infof("call done status=%q duration=%s result=%d bytes", args.Status, time.Since(started).Round(time.Millisecond), len(result))
	}()
	options := t.options
	rt, rtCancel, err := t.takeRuntime(&options)
	if err != nil {
		return "", err
	}
	runCtx, cancel := context.WithCancel(ctx)
	if args.TimeoutMs > 0 {
		cancel()
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(args.TimeoutMs)*time.Millisecond)
	}
	defer cancel()
	maxChars := t.options.MaxOutputChars
	if maxChars == 0 {
		maxChars = DefaultMaxOutputChars
	}
	budget := NewOutputBudget(maxChars, countToolCalls(args.Code, t.registry))
	t.setCall(runCtx, cancel, budget)
	defer t.clearCall()
	// qjs only checks the VM's own context for interruption, so ending this
	// call cancels the VM: a busy loop stops and the next call starts fresh.
	stop := context.AfterFunc(runCtx, rtCancel)
	defer stop()
	object, err := rt.EvalObject("codemode.js", args.Code)
	if err != nil && args.TimeoutMs > 0 && errors.Is(runCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		err = fmt.Errorf("JavaScript execution exceeded %dms: %w", args.TimeoutMs, qjs.ErrExecutionTimeout)
	}
	if runCtx.Err() != nil || errors.Is(err, qjs.ErrRuntimePoisoned) || errors.Is(err, qjs.ErrWasmTrap) {
		t.dropRuntime(rt, rtCancel)
	}
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal(CodemodeResult{Result: object, Calls: t.takeCalls()})
	if err != nil {
		return "", fmt.Errorf("runtime: encode result: %w", err)
	}
	return string(encoded), nil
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
	registry *FunctionRegistry, middleware *ToolMiddleware,
	onStart func(name string),
	budget func() *OutputBudget,
	onCall func(CallRecord),
) error {
	for _, tool := range registry.List() {
		if err := bindOneTool(r, tool, callCtx, middleware, onStart, budget, onCall); err != nil {
			return err
		}
	}
	return nil
}

func bindOneTool(r *Runtime, tool tools.Function, callCtx func() context.Context, middleware *ToolMiddleware, onStart func(name string), budget func() *OutputBudget, onCall func(CallRecord)) error {
	definition := tool.Definition()
	if err := ValidateFunction(&definition); err != nil {
		return err
	}
	if strings.Contains(definition.Name, ".") {
		return newError(ErrInvalidTool, msgOpcodeDot, definition.Name)
	}
	bound := tool
	r.rt.Context().SetAsyncFunc(definition.Name, func(this *qjs.This) {
		jsArgs := this.Args()
		arguments, err := opcodeArguments(&definition, jsArgs)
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
		started := time.Now()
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
				if b := budget(); b != nil {
					value = b.Limit(value)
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
		if onCall != nil {
			record := CallRecord{
				Name:       definition.Name,
				Arguments:  arguments,
				DurationMs: time.Since(started).Milliseconds(),
			}
			if out.err != nil {
				record.Error = out.err.Error()
				// Derive canceled from ctx/err, not call.Canceled: on the
				// ctx.Done arm the tool goroutine still owns call and writes
				// Canceled concurrently (data race, stale read).
				record.Canceled = errors.Is(out.err, context.Canceled) || errors.Is(out.err, context.DeadlineExceeded)
			} else {
				record.Result = recordResultText(out.result)
			}
			onCall(record)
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
	case protocol.ProxyValue:
		return ctx.NewProxyValue(proxy.Value), nil
	case *protocol.ProxyValue:
		if proxy == nil {
			return ctx.NewUndefined(), nil
		}
		return ctx.NewProxyValue(proxy.Value), nil
	}
	return qjs.ToJsValue(ctx, result)
}

func opcodeArguments(definition *tools.FunctionDefinition, jsArgs []*qjs.Value) (json.RawMessage, error) {
	names := make(map[string]struct{}, len(definition.Parameters))
	for i := range definition.Parameters {
		names[definition.Parameters[i].Name] = struct{}{}
	}
	values := make(map[string]any, len(definition.Parameters))
	for index := range definition.Parameters {
		parameter := &definition.Parameters[index]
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
	validated, err := ValidateArguments(definition, values)
	if err != nil {
		return nil, err
	}
	return json.Marshal(validated)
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

func acceptsObject(kind protocol.Kind) bool {
	switch kind {
	case protocol.KindObject, protocol.KindMap, protocol.KindAny:
		return true
	default:
		return false
	}
}
