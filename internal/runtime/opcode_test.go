package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	schemaruntime "github.com/bluespada/ox/internal/schema/runtime"
	schematools "github.com/bluespada/ox/internal/schema/tools"
)

type concatTool struct{}

func (concatTool) Definition() schematools.Tool {
	return schematools.Tool{
		Name:        "concat",
		Description: "concatenate two strings",
		Parameters: []schemaruntime.Property{
			schemaruntime.Required("left", "", schemaruntime.String()),
			schemaruntime.Optional("right", "", schemaruntime.String()),
		},
		Returns: schemaruntime.String(),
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

func (objectTool) Definition() schematools.Tool {
	return schematools.Tool{Name: "object", Returns: schemaruntime.Object(schemaruntime.Required("value", "", schemaruntime.String()))}
}

func (objectTool) Call(context.Context, json.RawMessage) (any, error) {
	return struct {
		Value string `json:"value"`
	}{Value: "hello"}, nil
}

type failingTool struct{}

func (failingTool) Definition() schematools.Tool {
	return schematools.Tool{Name: "failing", Returns: schemaruntime.String()}
}

func (failingTool) Call(context.Context, json.RawMessage) (any, error) {
	return nil, errors.New("boom")
}

type proxyTool struct{}

func (proxyTool) Definition() schematools.Tool {
	return schematools.Tool{Name: "make_proxy", Returns: schemaruntime.Proxy()}
}

func (proxyTool) Call(context.Context, json.RawMessage) (any, error) {
	value := &struct{ Name string }{Name: "opaque"}
	return schemaruntime.ProxyValue{Value: value}, nil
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

func (dottedTool) Definition() schematools.Tool {
	return schematools.Tool{Name: "ns.read", Returns: schemaruntime.String()}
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

func (echoTool) Definition() schematools.Tool {
	return schematools.Tool{
		Name:       "echo",
		Parameters: []schemaruntime.Property{schemaruntime.Required("text", "", schemaruntime.String())},
		Returns:    schemaruntime.String(),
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
