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
	CodemodeDescription = "Execute JavaScript in an isolated QuickJS VM and return the script's completion value. Strings return verbatim, other values as JSON, and undefined or null return empty. Tool functions are async and return promises; await them. Each call starts a new VM, so variables do not persist between calls."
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

	mu     sync.Mutex
	cancel context.CancelFunc
	tool   string
}

// NewCodemodeTool builds the codemode tool running code with options. Every
// tool is bound as an async global function inside each fresh runtime, and the
// built-in tools_search opcode is always added to the registry. When options
// carries a bus, the tool emits lifecycle events and cancels the running
// codemode call on an events.EventToolCancel signal.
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
		_ = options.Bus.On(events.EventToolCancel, func(_ context.Context, signal payload.ToolCancelPayload) {
			codemode.cancelCurrent(signal)
		})
	}
	return codemode
}

func (t *CodemodeTool) setCancel(cancel context.CancelFunc) {
	t.mu.Lock()
	t.cancel = cancel
	t.tool = ""
	t.mu.Unlock()
}

func (t *CodemodeTool) clearCancel() {
	t.mu.Lock()
	t.cancel = nil
	t.tool = ""
	t.mu.Unlock()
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

// Definition returns the codemode tool schema.
func (t *CodemodeTool) Definition() transport.Tool {
	return transport.Tool{
		Name:        CodemodeName,
		Description: CodemodeDescription,
		Parameters:  json.RawMessage(codemodeParameters),
	}
}

// Call prints the arguments, validates them, and evaluates the code in a fresh
// runtime bounded by the call timeout and context.
func (t *CodemodeTool) Call(ctx context.Context, arguments json.RawMessage) (string, error) {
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
	options := t.options
	if args.TimeoutMs > 0 {
		options.MaxExecutionTime = args.TimeoutMs
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	t.setCancel(cancel)
	defer t.clearCancel()
	options.Context = runCtx
	rt, err := New(&options)
	if err != nil {
		return "", err
	}
	defer rt.Close()
	if err := rt.bindTools(runCtx, t.registry, args.Code, t.middleware, t.setCurrentTool); err != nil {
		return "", err
	}
	return rt.Eval("codemode.js", args.Code)
}

// bindTools registers each tool as an async global function taking its
// parameters positionally. The JS side receives a Promise for every call;
// arguments arrive as JSON values and are passed to Call as a JSON object
// keyed by parameter name. The result is resolved with a string, undefined, or
// a converted object, and a Go error rejects the promise.
func (r *Runtime) bindTools(
	ctx context.Context,
	registry *ToolRegistry,
	code string,
	middleware *ToolMiddleware,
	onStart func(name string),
) error {
	budget := NewOutputBudget(r.maxOutputChars, countToolCalls(code, registry))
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
			arguments, err := opcodeArguments(definition, this.Args())
			if err != nil {
				rejectPromise(this, err)
				return
			}
			call := &ToolCall{Name: definition.Name, Arguments: arguments}
			if onStart != nil {
				onStart(definition.Name)
			}
			var result any
			runErr := middleware.Run(ctx, call, func(callCtx context.Context) error {
				value, err := bound.Call(callCtx, arguments)
				if err != nil {
					return err
				}
				result = budget.Limit(value)
				call.Result = result
				return nil
			})
			if runErr != nil {
				rejectPromise(this, runErr)
				return
			}
			value, err := opcodeResult(this.Context(), result)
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
