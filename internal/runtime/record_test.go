package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

func TestShouldRecordNestedCallsInTheCodemodeResult(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, caseTool{})

	got, err := callValue(t, tool, `await greet("a")`)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "hi a" {
		t.Fatalf("value = %q, want hi a", got)
	}
	calls := callsOf(t, mustRaw(t, tool, `await greet("a")`))
	if len(calls) != 1 || calls[0].Name != "greet" || calls[0].Result != "hi a" {
		t.Fatalf("calls = %+v, want one greet call with its result", calls)
	}
	if string(calls[0].Arguments) != "{\"name\":\"a\"}" {
		t.Fatalf("arguments = %s, want the call's JSON arguments", calls[0].Arguments)
	}
}

func TestShouldRecordFailedNestedCallWithItsError(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, failingTool{})

	raw, err := json.Marshal(map[string]string{
		"code":   `try { await failing() } catch (err) {} return {caught: true}`,
		"status": "fail",
	})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	got, err := tool.Call(context.Background(), raw)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	calls := callsOf(t, got)
	if len(calls) != 1 || calls[0].Name != "failing" || calls[0].Error != "boom" {
		t.Fatalf("calls = %+v, want the failing call with its error", calls)
	}
}

func TestShouldReturnErrResultNotObjectWhenCodemodeReturnsArray(t *testing.T) {
	tool := testCodemodeTool(nil)

	_, err := tool.Call(context.Background(), json.RawMessage(`{"code":"[1]","status":"array"}`))
	if !errors.Is(err, ErrResultNotObject) {
		t.Fatalf("Call() error = %v, want ErrResultNotObject", err)
	}
}

func TestShouldReturnErrResultNotObjectWhenCodemodeReturnsNull(t *testing.T) {
	tool := testCodemodeTool(nil)

	_, err := tool.Call(context.Background(), json.RawMessage(`{"code":"null","status":"null"}`))
	if !errors.Is(err, ErrResultNotObject) {
		t.Fatalf("Call() error = %v, want ErrResultNotObject", err)
	}
}

func TestShouldStartWithNoRecordedCallsWhenTheNextCodemodeCallRuns(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, caseTool{})

	if _, err := callValue(t, tool, `await greet("a")`); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	got, err := tool.Call(context.Background(), json.RawMessage(`{"code":"return {done: true}","status":"s"}`))
	if err != nil {
		t.Fatalf("second Call() error = %v", err)
	}
	if calls := callsOf(t, got); len(calls) != 0 {
		t.Fatalf("calls = %+v, want none on the next call", calls)
	}
}

// mustRaw runs code through tool and returns the raw envelope.
func mustRaw(t *testing.T, tool *CodemodeTool, code string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"code": wrapped(code), "status": "s"})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	got, err := tool.Call(context.Background(), raw)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	return got
}

type caseTool struct{}

func (caseTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:       "greet",
		Parameters: []protocol.Property{protocol.Required("name", "", protocol.String())},
		Returns:    protocol.String(),
	}
}

func (caseTool) Call(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, err
	}
	return "hi " + args.Name, nil
}
