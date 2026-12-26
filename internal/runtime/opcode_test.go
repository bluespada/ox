package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

type concatTool struct{}

func (concatTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        "concat",
		Description: "concatenate two strings",
		Parameters: []protocol.Property{
			protocol.Required("left", "", protocol.String()),
			protocol.Optional("right", "", protocol.String()),
		},
		Returns: protocol.String(),
	}
}

func (concatTool) Call(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Left  string `json:"left"`
		Right string `json:"right"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", err
	}
	return args.Left + args.Right, nil
}

type objectTool struct{}

func (objectTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Name: "object", Returns: protocol.Object(protocol.Required("value", "", protocol.String()))}
}

func (objectTool) Call(context.Context, json.RawMessage) (any, error) {
	return struct {
		Value string `json:"value"`
	}{Value: "hello"}, nil
}

type failingTool struct{}

func (failingTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Name: "failing", Returns: protocol.String()}
}

func (failingTool) Call(context.Context, json.RawMessage) (any, error) {
	return nil, errors.New("boom")
}

type proxyTool struct{}

func (proxyTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Name: "make_proxy", Returns: protocol.Proxy()}
}

func (proxyTool) Call(context.Context, json.RawMessage) (any, error) {
	value := &struct{ Name string }{Name: "opaque"}
	return protocol.ProxyValue{Value: value}, nil
}

func TestShouldReturnOpaqueProxyWhenToolReturnsProxyValue(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, proxyTool{})

	got, err := tool.Call(context.Background(), json.RawMessage(`{"code":"(await make_proxy()) instanceof QJS_PROXY_VALUE","status":"proxy"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "true" {
		t.Fatalf("Call() = %q, want true", got)
	}
}

func TestShouldRejectPromiseWhenBoundToolFails(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, failingTool{})

	_, err := tool.Call(context.Background(), json.RawMessage(`{"code":"await failing()","status":"fail"}`))
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Call() error = %v, want boom", err)
	}
}

type dottedTool struct{}

func (dottedTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Name: "ns.read", Returns: protocol.String()}
}

func (dottedTool) Call(context.Context, json.RawMessage) (any, error) {
	return "", nil
}

func TestShouldReturnObjectWhenBoundToolReturnsStruct(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, objectTool{})

	got, err := tool.Call(context.Background(), json.RawMessage(`{"code":"(await object()).value","status":"object"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "hello" {
		t.Fatalf("Call() = %q, want hello", got)
	}
}

func TestShouldCallBoundToolWhenCodemodeInvokesOpcode(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, concatTool{})

	got, err := tool.Call(context.Background(), json.RawMessage(`{"code":"await concat(\"a\", \"b\")","status":"concat"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "ab" {
		t.Fatalf("Call() = %q, want ab", got)
	}
}

func TestShouldMergeNamedOptionsObjectWhenPassedAsLastArgument(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, concatTool{})

	got, err := tool.Call(context.Background(), json.RawMessage(`{"code":"await concat(\"a\", {right: \"b\"})","status":"named"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "ab" {
		t.Fatalf("Call() = %q, want ab", got)
	}
}

func TestShouldMergeNamedOptionsObjectWhenPassedAsSingleObject(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, concatTool{})

	got, err := tool.Call(context.Background(), json.RawMessage(`{"code":"await concat({left: \"a\", right: \"b\"})","status":"named"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "ab" {
		t.Fatalf("Call() = %q, want ab", got)
	}
}

func TestShouldOmitMissingOptionalArgumentWhenCodemodeInvokesOpcode(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, concatTool{})

	got, err := tool.Call(context.Background(), json.RawMessage(`{"code":"await concat(\"a\")","status":"concat"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "a" {
		t.Fatalf("Call() = %q, want a", got)
	}
}

func TestShouldRejectDottedToolNameWhenBindingOpcodes(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, dottedTool{})

	_, err := tool.Call(context.Background(), json.RawMessage(`{"code":"1","status":"noop"}`))
	if !errors.Is(err, ErrInvalidTool) {
		t.Fatalf("Call() error = %v, want ErrInvalidTool", err)
	}
}

type echoTool struct{}

func (echoTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:       "echo",
		Parameters: []protocol.Property{protocol.Required("text", "", protocol.String())},
		Returns:    protocol.String(),
	}
}

func (echoTool) Call(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", err
	}
	return args.Text, nil
}

func TestShouldReturnFullToolOutputToScript(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, echoTool{})

	code := `const a = await echo("x".repeat(1000)); (await echo(a)).length`
	raw, err := json.Marshal(map[string]string{"code": code, "status": "roundtrip"})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	got, err := tool.Call(context.Background(), raw)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "1000" {
		t.Fatalf("Call() = %q, want 1000", got)
	}
}
