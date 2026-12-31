package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

const codeJSON = "{\"code\":\"await mcp__dyn__echo('x')\",\"status\":\"s\"}"

type dynEchoTool struct{}

func (dynEchoTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        "mcp__dyn__echo",
		Description: "Echo from a dynamic tool",
		Parameters:  []protocol.Property{protocol.Required("text", "Text to echo.", protocol.String())},
		Deferred:    true,
		Returns:     protocol.String(),
	}
}

func (dynEchoTool) Call(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, err
	}
	return args.Text, nil
}

func TestShouldBindDynamicToolWhenRegisteredAfterVMCreated(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)
	got, err := callValue(t, tool, "1")
	if err != nil {
		t.Fatal(err)
	}
	if got != "1" {
		t.Fatalf("warmup = %q", got)
	}
	if err := tool.Register(dynEchoTool{}); err != nil {
		t.Fatal(err)
	}
	got, err = callValue(t, tool, "await mcp__dyn__echo('hi')")
	if err != nil {
		t.Fatal(err)
	}
	if got != "hi" {
		t.Fatalf("call = %q, want hi", got)
	}
}

func TestShouldRejectDynamicRegisterWhenRunInFlight(t *testing.T) {
	blocker := &blockingDynTool{started: make(chan struct{}), release: make(chan struct{})}
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, blocker)
	t.Cleanup(tool.Close)
	done := make(chan error, 1)
	go func() {
		_, err := tool.Call(context.Background(), json.RawMessage(codeJSON))
		done <- err
	}()
	select {
	case <-blocker.started:
	case <-time.After(2 * time.Second):
		t.Fatal("blocking tool never started")
	}
	err := tool.Register(dynEchoTool{})
	if err == nil {
		t.Fatal("Register() = nil error, want busy refusal while a call is in flight")
	}
	if !strings.Contains(errString(err), "busy") {
		t.Fatalf("Register() = %v, want busy refusal", err)
	}
	close(blocker.release)
	// Drain the finished call; its envelope error is not the contract here.
	<-done //nolint:errcheck // envelope error deliberately ignored
}

type blockingDynTool struct {
	started chan struct{}
	release chan struct{}
}

func (b *blockingDynTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Name: "mcp__dyn__echo", Deferred: true, Returns: protocol.String()}
}

func (b *blockingDynTool) Call(_ context.Context, _ json.RawMessage) (any, error) {
	close(b.started)
	<-b.release
	return "x", nil
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestShouldUnregisterDynamicToolWhenRemoved(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)
	if _, err := callValue(t, tool, "1"); err != nil {
		t.Fatal(err)
	}
	if err := tool.Register(dynEchoTool{}); err != nil {
		t.Fatal(err)
	}
	if err := tool.Unregister("mcp__dyn__echo"); err != nil {
		t.Fatal(err)
	}
	_, err := callValue(t, tool, "await mcp__dyn__echo('hi')")
	if err == nil {
		t.Fatal("call after unregister = nil error, want failure")
	}
}

func TestShouldRefuseDuplicateDynamicNameWhenRegistered(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)
	if err := tool.Register(dynEchoTool{}); err != nil {
		t.Fatal(err)
	}
	if err := tool.Register(dynEchoTool{}); err == nil {
		t.Fatal("second Register = nil, want error")
	}
}
