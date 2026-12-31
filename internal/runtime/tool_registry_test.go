package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

func TestShouldRankToolByQueryWhenRegistrySearchCalled(t *testing.T) {
	registry := NewFunctionRegistry()
	registry.Register(concatTool{})
	registry.Register(fileReadTool{})

	matches := registry.Search("read file contents", 5)
	if len(matches) == 0 || matches[0].Name != "file_read" {
		t.Fatalf("Search() = %+v, want file_read first", matches)
	}
}

func TestShouldReturnToolSignatureWhenToolsSearchCalledFromCodemode(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil, fileReadTool{})

	got, err := callValue(t, tool, `(await tools_search("read file"))[0].name`)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "file_read" {
		t.Fatalf("Call() = %q, want file_read", got)
	}
}

func TestShouldRejectEmptyQueryWhenToolsSearchCalled(t *testing.T) {
	options := DefaultOptions()
	tool := NewCodemodeTool(&options, nil)

	_, err := tool.Call(context.Background(), json.RawMessage(`{"code":"await tools_search(\"\")","status":"search"}`))
	if err == nil || !strings.Contains(err.Error(), "query is required") {
		t.Fatalf("Call() error = %v, want query required error", err)
	}
}

type deferredTool struct{}

func (deferredTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        "deferred_op",
		Description: "Hidden from the prompt",
		Deferred:    true,
		Returns:     protocol.String(),
	}
}

func (deferredTool) Call(context.Context, json.RawMessage) (any, error) { return "x", nil }

func TestShouldExcludeDeferredFunctionsFromAdvertised(t *testing.T) {
	registry := NewFunctionRegistry()
	registry.Register(deferredTool{})
	registry.Register(fileReadTool{})

	got := registry.Advertised()
	if len(got) != 1 || got[0].Definition().Name != "file_read" {
		names := make([]string, len(got))
		for i, fn := range got {
			names[i] = fn.Definition().Name
		}
		t.Fatalf("Advertised() = %v, want [file_read]", names)
	}
	// Deferred functions stay searchable.
	if matches := registry.Search("hidden prompt", 5); len(matches) == 0 || matches[0].Name != "deferred_op" {
		t.Fatalf("Search() = %+v, want deferred_op discoverable", matches)
	}
}

type fileReadTool struct{}

func (fileReadTool) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{
		Name:        "file_read",
		Description: "Read file contents from disk",
		Parameters: []protocol.Property{
			protocol.Required("path", "Path to the file to read.", protocol.String()),
		},
		Returns: protocol.String(),
	}
}

func (fileReadTool) Call(context.Context, json.RawMessage) (any, error) {
	return "content", nil
}
